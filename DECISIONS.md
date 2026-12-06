# DECISIONS.md

Semua rujukan ke file ada di `internal/shipment/` kecuali disebut lain.

## 1. Asumsi

| Ambiguitas | Asumsi | Alasan / lokasi |
|---|---|---|
| Aturan 3 ("batal kapan saja sebelum delivered") bertentangan dengan aturan 4 ("sekali in_transit tidak bisa batal"). | Batal hanya boleh dari `created` dan `picked_up`. | Aturan 4 lebih spesifik dan lebih aman: barang yang sedang di jalan tidak bisa "dibatalkan" secara fisik. `CheckTransition` di `model.go`. |
| Status diubah ke status yang sama (`picked_up` → `picked_up`). | Ditolak 409 `invalid_transition`. | "Tidak boleh loncat atau mundur" saya baca sebagai: hanya satu langkah maju yang sah. Retry yang aman untuk create sudah ditangani Idempotency-Key. |
| Boleh `picked_up` tanpa driver? Spesifikasi diam. | Tidak. 409 `driver_required`. | Barang tidak bisa diambil tanpa orang yang mengambil. Kalau dibiarkan, shipment aktif tanpa driver tidak terhitung di kuota siapa pun. `CheckTransition(from, to, hasDriver)`. |
| Kapan driver boleh di-assign atau diganti? | Hanya saat `created`. Assign ulang ke driver yang sama = 200 tanpa perubahan. Ganti driver selama masih `created` diperbolehkan. | Setelah `picked_up`, barang sudah dipegang driver. Mengganti driver di sistem tanpa serah terima fisik membuat data tidak sesuai kenyataan. `Repository.Assign`. |
| Tidak ada endpoint untuk driver. | 5 driver di-seed di migrasi. `driver_id` yang tidak ada → 422 `driver_not_found`. | 422 karena request-nya berbentuk benar, tetapi merujuk ke data yang tidak ada. `internal/db/migrations/0001_init.sql`. |
| Idempotency-Key: wajib atau tidak, cakupan, masa berlaku. | Opsional, cakupan global, tidak kedaluwarsa. Replay mengembalikan 201 + header `Idempotent-Replayed: true`. | Tanpa autentikasi tidak ada identitas client untuk membatasi cakupan key. Detail di poin 3. |
| Bentuk pagination. | `page` + `limit` (default 20, maks 100), urut `id DESC`. | Paling sederhana untuk client. Batasnya dibahas di poin 6. `Service.List`. |
| Validasi body create. | `origin`/`destination` wajib, di-trim, maks 100 karakter, tidak boleh sama. `weight_kg` > 0 dan ≤ 100.000. Field tidak dikenal ditolak. | Field tidak dikenal ditolak (`decodeJSON` di `handler.go`) supaya typo seperti `"weight"` jadi 400, bukan berat 0 yang diam-diam. |
| Isi riwayat (aturan 7). | `shipment_status_history(from_status, to_status, changed_at)`. Entri pembuatan memakai `from_status = NULL`. Assign driver tidak masuk riwayat status. | Aturan 7 hanya menyebut perubahan status. `addHistory` di `repository.go`, dipanggil dalam transaksi yang sama dengan perubahannya. |
| Bentuk ID dan method. | `id` angka (BIGSERIAL). Ubah status lewat `POST`, sesuai tabel endpoint di soal. | Mengikuti soal apa adanya. |
| `mis/schema.sql` menyebut "Bagian E". | Maksudnya Bagian C. | Isinya jelas dipakai untuk laporan MIS. |
| "Peringkat 1 dan 2" di laporan MIS. | Pakai `DENSE_RANK`. | Dijelaskan di `mis/MIS.md`. Dengan `RANK`, peringkat 2 hilang kalau ada yang seri di peringkat 1. |

## 2. Konkurensi

Skenario: driver D memegang 4 shipment aktif. Request R1 (shipment S1) dan R2 (S2) masuk bersamaan. Keduanya menjalankan `Repository.Assign` di `repository.go`, masing-masing dalam transaksinya sendiri.

1. Keduanya menjalankan `SELECT id FROM drivers WHERE id = D FOR UPDATE`. R1 mendapat lock baris driver lebih dulu, dan **R2 menunggu** di statement ini.
2. R1 mengunci S1 (`SELECT ... FROM shipments WHERE id = S1 FOR UPDATE`), memastikan statusnya `created`, lalu menghitung shipment aktif D: 4 < 5. R1 meng-update `driver_id`, commit, dan lock driver lepas.
3. R2 lanjut. Karena Postgres (READ COMMITTED) mengambil snapshot baru per statement, `COUNT(*)` milik R2 sudah melihat hasil commit R1: **5**. R2 mengembalikan `ErrDriverFull`, transaksi di-rollback, dan client menerima 409 `driver_at_capacity`.

Yang mencegah 6 shipment adalah **lock baris driver**: semua assign untuk driver yang sama diproses satu per satu, sehingga hitungan tidak pernah basi. Urutan lock selalu driver, lalu shipment, sedangkan `UpdateStatus` hanya mengunci shipment. Jadi tidak ada siklus deadlock. Perubahan status tidak pernah membuat shipment kembali aktif, sehingga tidak perlu ikut mengunci driver.

Kelemahan:
- Aturan ini hanya dijaga oleh kode. Jalur lain yang mengisi `driver_id` tanpa mengambil lock yang sama (import massal, SQL manual) bisa melanggarnya, karena tidak ada constraint di database.
- Assign ke driver yang sama diantrekan. Untuk satu driver itu wajar, tapi tidak ada `lock_timeout`, jadi transaksi yang lambat membuat yang lain menunggu tanpa batas.
- `COUNT(*)` dijalankan setiap assign. Index parsial `idx_shipments_driver_active` membuatnya murah, tapi tetap ada biaya.

Alternatifnya: kolom `active_count` di `drivers` dengan `CHECK (active_count <= 5)`, atau isolation `SERIALIZABLE` dengan retry. Keduanya lebih rumit untuk waktu yang ada. Test-nya: `TestAssign_ConcurrentRequestsNeverExceedDriverCapacity` (poin 5).

## 3. Idempotency

`Service.Create` (`service.go`) men-trim input, membulatkan `weight_kg` ke 2 desimal, lalu menghitung `requestHash`, yaitu SHA-256 dari body yang sudah dinormalisasi. `Repository.Create` menyimpan key di tabel `idempotency_keys (key PRIMARY KEY, request_hash, shipment_id)` dengan `INSERT ... ON CONFLICT (key) DO NOTHING`, **dalam transaksi yang sama** dengan insert shipment dan riwayatnya. Key hanya tersimpan kalau shipment-nya juga tersimpan, dan sebaliknya.

- **Key sama, body sama** (retry): `RowsAffected() == 0`. Kode membaca `shipment_id` yang tersimpan dan mengembalikan shipment itu dengan 201 dan header `Idempotent-Replayed: true`. Tidak ada shipment kedua.
- **Key sama, body berbeda**: hash tidak cocok. `ErrIdempotencyMismatch` → 422 `idempotency_key_reused`. Ini lebih aman daripada diam-diam mengembalikan shipment lama, yang membuat client mengira data barunya tersimpan.
- **Dua request dengan key sama bersamaan**: request kedua **menunggu** di `INSERT ... ON CONFLICT`, karena Postgres menahan insert dengan nilai unik yang sama sampai transaksi pertama selesai. Kalau yang pertama commit, yang kedua melihat konflik dan mengembalikan shipment yang sama. Kalau yang pertama gagal (rollback), yang kedua lanjut membuat shipment. `TestCreate_IdempotencyKey` menjalankan 10 request bersamaan dan memastikan hanya satu shipment.

Batasan: key berlaku global (dua client berbeda bisa bentrok, karena belum ada autentikasi), tidak pernah kedaluwarsa (tabel terus tumbuh), dan replay mengembalikan **kondisi shipment saat ini**, bukan salinan response pertama.

## 4. Error handling — `POST /shipments/{id}/assign`

Urutannya sesuai kode: `handler.assign` → `Service.Assign` → `Repository.Assign`. Pemetaan error ke HTTP ada di `statusFor` (`handler.go`).

| Kegagalan | HTTP | `code` | Pesan |
|---|---|---|---|
| `{id}` bukan angka positif (`pathID`) | 400 | `invalid_input` | `invalid input: id must be a positive number` |
| Body bukan JSON valid, ada field tidak dikenal, atau tipe salah (`decodeJSON`) | 400 | `invalid_input` | `invalid input: request body must be valid JSON with the documented fields: <detail>` |
| `driver_id` tidak ada atau ≤ 0 | 400 | `invalid_input` | `invalid input: driver_id is required and must be a positive number` |
| Driver tidak ada | 422 | `driver_not_found` | `driver not found` |
| Shipment tidak ada | 404 | `shipment_not_found` | `shipment not found` |
| Status bukan `created` | 409 | `not_assignable` | `a driver can only be assigned while the shipment is created (current status: in_transit)` |
| Driver sudah memegang 5 shipment aktif | 409 | `driver_at_capacity` | `driver already has 5 active shipments` |
| Sudah di-assign ke driver yang sama | 200 | – | Shipment dikembalikan tanpa perubahan |
| Error database (koneksi putus, query gagal, commit gagal) | 500 | `internal_error` | `internal server error`. Detail asli hanya di log server (`ErrorHandler`), bersama method dan path. |
| Panic di handler | 500 | `internal_error` | Ditangkap middleware `recover` di `cmd/api/main.go` dan diteruskan ke `ErrorHandler`, sehingga server tidak mati. |

`pgx.BeginFunc` otomatis me-rollback transaksi kalau fungsi di dalamnya mengembalikan error. Jadi tidak ada transaksi yang bocor di jalur mana pun, termasuk saat commit gagal.

## 5. Pilihan test

1. **`TestCheckTransition`** (`rules_test.go`): seluruh aturan status ada di satu fungsi murni, jadi semua kasus bisa didaftar tanpa database. Kasus terpentingnya adalah konflik aturan 3 vs 4, yang menunjukkan asumsi saya tertulis sebagai kode.
2. **`TestAssign_ConcurrentRequestsNeverExceedDriverCapacity`** (`integration_test.go`): bug kapasitas hanya muncul saat request bersamaan. Bug ini diam-diam (tidak ada error) dan tidak akan tertangkap test manual, jadi harus diuji dengan Postgres asli. Saya memastikan test ini benar-benar bermakna dengan **menghapus `FOR UPDATE` di baris driver**: test gagal 5 dari 5 kali (10 assign lolos, bukan 5). Setelah lock dikembalikan, test lolos 5 dari 5 kali.
3. **`TestCreate_IdempotencyKey`** (`integration_test.go`): lewat handler HTTP asli, 10 request dengan key sama dikirim bersamaan, lalu key yang sama dipakai dengan body berbeda. Ini menguji header, hash, unique constraint, dan pemetaan 422 sekaligus.

Test yang **tidak** saya tulis padahal penting:
- Dua perubahan status bersamaan pada shipment yang sama (`UpdateStatus` dengan `FOR UPDATE`). Polanya sama dengan test kapasitas, jadi saya prioritaskan yang aturan bisnisnya lebih rumit.
- Test HTTP untuk setiap kode error. Pemetaannya sederhana dan sudah saya cek manual dengan `curl`.
- Test bahwa riwayat status selalu tercatat.
- Mutation check untuk test idempotency (menghapus logika key dan memastikan test gagal). Ini baru saya lakukan untuk test kapasitas.

## 6. Skala — `GET /shipments` 100x lebih besar

Yang pertama saya periksa: `EXPLAIN (ANALYZE, BUFFERS)` dari dua query di `Repository.List`.

1. **`SELECT COUNT(*) FROM shipments [WHERE status = $1]`** dijalankan **setiap request** untuk `meta.total`. Di tabel besar ini menghitung jutaan baris tiap kali, dan kemungkinan besar inilah yang paling lambat. Perubahannya: hapus `total` yang eksak dan ganti dengan `has_more` (ambil `limit + 1` baris), atau pakai estimasi atau cache.
2. **`ORDER BY id DESC LIMIT $n OFFSET $m`**: `OFFSET` tetap membaca lalu membuang semua baris sebelumnya, sehingga halaman jauh makin lambat. Gantinya **keyset pagination**: `WHERE status = $1 AND id < $cursor ORDER BY id DESC LIMIT $n`.

Index yang sudah ada mendukung kedua bentuk ini: `idx_shipments_status_id ON shipments (status, id DESC)` untuk filter status (index scan langsung dari cursor), dan primary key `id` untuk list tanpa filter. Saya akan memastikan di `EXPLAIN` bahwa query memakai index ini tanpa langkah `Sort`.

## 7. Yang sengaja dilewati

| Dilewati | Risiko di production |
|---|---|
| Autentikasi dan otorisasi (soal meminta tidak dikerjakan) | Siapa pun bisa membuat, meng-assign, dan membatalkan shipment. Idempotency-Key tidak bisa dibatasi per client. |
| Kedaluwarsa dan pembersihan `idempotency_keys` | Tabel tumbuh terus. Perlu TTL (misalnya 24 jam) dan job pembersih. |
| `statement_timeout` / `lock_timeout` | Transaksi yang macet membuat request lain menunggu lama dan menahan koneksi. |
| Endpoint driver, unassign, dan riwayat assign | Driver hanya dari seed. Pergantian driver tidak tercatat, jadi sulit diaudit. |
| Constraint kapasitas di level database | Aturan 5 bisa dilanggar oleh jalur selain API (poin 2). |
| Migrasi yang aman untuk banyak instance (`internal/db/db.go`) | Dua instance yang start bersamaan bisa menjalankan migrasi yang sama. Ada catatan `shortcut:` di kodenya. Di production saya akan pakai tool migrasi khusus yang dijalankan sekali saat deploy. |
| Logging terstruktur, metrics, rate limiting, Docker untuk API, Swagger | Lebih sulit memantau dan melindungi service. Soal meminta Docker dan Swagger tidak dikerjakan. |

## 8. Penggunaan AI

Saya memakai Claude (Anthropic) sebagai asisten selama mengerjakan test ini:
- membuat kerangka project dan sebagian besar kode awal handler, service, dan repository
- menulis query SQL Bagian C
- menjalankan kode review Bagian B untuk membuktikan bug-nya
- menyusun draf dokumen

Setiap keputusan saya periksa, dan saya jalankan sendiri hasilnya: test, `curl` ke setiap endpoint, `EXPLAIN`.

Output AI yang salah dan saya koreksi:
- **Test konkurensi versi pertama** memakai driver yang sudah memegang 4 shipment, lalu mengirim 10 assign bersamaan dan mengharapkan tepat 1 berhasil. Test itu **tetap lolos walaupun `FOR UPDATE` di baris driver dihapus**, artinya test-nya tidak membuktikan apa pun. Saya mencoba memperbanyak request dan memanaskan pool koneksi, tetapi skenario "mulai dari 4" tetap tidak memunculkan race dengan andal, dan saya belum bisa menjelaskan penyebabnya dengan pasti. Test akhirnya saya ubah: driver mulai dari 0, 10 assign bersamaan, harus tepat 5 yang berhasil. Versi ini gagal tanpa lock dan lolos dengan lock.
- **Template awal memakai Gin dan menyertakan Swagger/OpenAPI**, padahal soal mewajibkan Fiber dan meminta tidak menghabiskan waktu untuk Swagger. Saya menulis ulang handler dengan Fiber (`handler.go`, termasuk `ErrorHandler` terpusat) dan tidak menyertakan Swagger.

## 9. Koreksi untuk video walkthrough

Setelah menonton ulang video, ada tiga penjelasan saya yang kurang tepat. Kodenya tidak berubah; yang keliru hanya cara saya menjelaskannya.

| Menit | Yang saya ucapkan | Yang benar |
|---|---|---|
| ±06:10 | Kalau Idempotency-Key sudah ada, request ditolak. | Key sama **dan body sama** mengembalikan shipment yang sudah ada (201 + header `Idempotent-Replayed: true`). Yang ditolak (422 `idempotency_key_reused`) hanya key sama dengan body **berbeda**. |
| ±07:00 | Request bersamaan dengan key yang sama ditahan oleh `FOR UPDATE` yang dijelaskan sebelumnya. | Idempotency tidak memakai `FOR UPDATE`. Yang menahan request kedua adalah **primary key unik** pada `idempotency_keys.key` bersama `INSERT ... ON CONFLICT (key) DO NOTHING`: Postgres menahan insert kedua dengan key yang sama sampai transaksi pertama selesai. `FOR UPDATE` hanya dipakai di assign (baris driver dan shipment) dan ubah status (baris shipment). |
| ±10:34 | Dengan `warmPool`, semua request memakai satu koneksi yang sama. | Setiap request memakai **koneksinya sendiri** (10 koneksi). `warmPool` hanya membuka ke-10 koneksi itu **lebih dulu**, supaya tidak ada request yang tertunda karena membuka koneksi baru dan transaksinya benar-benar bertabrakan. Kalau semua request memakai satu koneksi, transaksinya justru berjalan satu per satu dan race tidak mungkin terjadi. |
