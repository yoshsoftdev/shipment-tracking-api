# Bagian B — Code Review `review/handler.go`

PR: "Tambah endpoint assign driver + list shipment dengan nama driver. Sudah dites manual, jalan lancar."

Selain membaca kodenya, saya menjalankan `ListShipments` dan `AssignDriver` dengan `httptest` terhadap database `mis` (seed Bagian C).
Hasil yang dikutip di bawah ("**Terbukti:**") berasal dari percobaan itu. Probe-nya sementara dan tidak ikut di-commit.

Diurutkan dari yang paling berbahaya.

---

## 1. SQL injection di filter `status` (baris 30–32) — KRITIS

```go
query += " WHERE status = '" + status + "'"
```

**Kenapa berbahaya:** nilai `status` dari URL langsung masuk ke teks SQL. Siapa pun yang bisa memanggil endpoint ini bisa membaca
tabel lain. Tergantung hak akses user database, ia juga bisa mengubah atau menghapus data.

**Terbukti:** `GET /shipments?status=x' UNION SELECT id, name, 1 FROM drivers --` mengembalikan 200 berisi seluruh nama driver di
field `status`. `?status=x' OR status<>'created` mengabaikan filter.

**Perbaikan:** pakai parameter, dan validasi `status` terhadap daftar status yang sah (400 kalau tidak dikenal).

```go
if status != "" && !validStatus[status] { /* 400 */ }
rows, err := h.DB.QueryContext(ctx, `SELECT ... FROM shipments WHERE ($1 = '' OR status = $1) ...`, status)
```

## 2. Transaksi bocor: tidak ada `Rollback`, error `Commit` diabaikan (baris 76–98) — TINGGI

Kalau `UPDATE` atau `INSERT` gagal, handler `return` tanpa `tx.Rollback()`. Lalu `tx.Commit()` dipanggil tanpa memeriksa error-nya.

**Kenapa berbahaya:**
- Koneksi yang memegang transaksi itu tidak pernah kembali ke pool. Setiap kegagalan mengurangi satu koneksi. Setelah pool habis,
  **semua endpoint** (bukan cuma assign) menunggu koneksi dan service terlihat mati.
  **Terbukti:** setelah satu assign gagal, `db.Stats().InUse` naik dan tidak turun lagi.
- Transaksi yang menggantung juga menahan row lock dari `UPDATE` sampai koneksinya ditutup.
- Kalau `Commit` gagal (koneksi putus, serialization error), client tetap menerima `200 ok` padahal tidak ada yang tersimpan.

**Perbaikan:** `defer tx.Rollback()` tepat setelah `Begin` (aman dipanggil setelah commit), lalu cek `if err := tx.Commit(); err != nil { 500 }`.

## 3. Race condition pada batas 5 shipment per driver (baris 61–82) — TINGGI

Jumlah shipment aktif dihitung **di luar transaksi dan tanpa lock**, baru setelah itu `UPDATE` dijalankan.

**Skenario:** driver memegang 4 shipment aktif. Dua request assign masuk bersamaan. Keduanya membaca `active = 4`, keduanya lolos
cek `>= 5`, keduanya meng-update, dan driver memegang 6. Aturan bisnis dilanggar tanpa ada error apa pun, dan baru ketahuan di lapangan.

**Perbaikan:** dalam satu transaksi, kunci dulu baris driver (`SELECT id FROM drivers WHERE id = $1 FOR UPDATE`), baru hitung dan
update. Semua assign ke driver yang sama jadi antre. Ini yang saya lakukan di `internal/shipment/repository.go` (`Assign`), dan test
`TestAssign_ConcurrentRequestsNeverExceedDriverCapacity` gagal kalau lock itu dihapus. Alternatif lain: isolation `SERIALIZABLE`
dengan retry, atau `UPDATE ... WHERE (SELECT COUNT(*) ...) < 5` dalam satu statement.

## 4. `ListShipments` gagal total kalau ada satu shipment tanpa driver (baris 22, 44) — TINGGI

`DriverID` bertipe `int64`, padahal `driver_id` nullable. Shipment baru (`created`) wajar belum punya driver.

**Terbukti:** `GET /shipments` di seed (shipment #18 belum punya driver) mengembalikan
`500: converting NULL to int64 is unsupported`. Artinya endpoint list **tidak bisa dipakai sama sekali** begitu ada satu shipment
baru. Ini juga menunjukkan "dites manual" hanya dilakukan dengan data yang semuanya sudah punya driver.

**Perbaikan:** `DriverID *int64` / `sql.NullInt64` dan `DriverName *string`, ditambah `LEFT JOIN drivers` (lihat no. 7).

## 5. Input assign dibaca dari tempat yang salah, error parsing diabaikan, dan tidak ada validasi (baris 56–58, 82)

- Route-nya `POST /shipments/{id}/assign`, tetapi kode membaca `shipment_id` dari **query string**. Komentar dan spesifikasi
  menyebut `driver_id` ada di body. Dengan request yang sesuai spesifikasi, `shipmentID` selalu 0.
- Error `ParseInt` dibuang dengan `_`, jadi input kosong atau rusak menjadi `0`.
- Tidak ada cek bahwa shipment ada (`RowsAffected() == 0`), bahwa driver ada, atau bahwa status shipment masih boleh di-assign.

**Skenario:** `UPDATE ... WHERE id = 0` tidak mengubah apa pun dan tidak error. Kalau `shipment_events` tidak punya foreign key,
event "assigned to driver 0" tetap tercatat dan client menerima `200 ok`, padahal tidak ada yang di-assign. Shipment yang sudah
`delivered` atau `cancelled` juga bisa di-assign ulang dan ikut menghabiskan kuota driver kalau statusnya dihitung salah.
**Terbukti:** `POST /shipments/7/assign` tanpa parameter tetap menjalankan `UPDATE` dengan id 0, tidak ditolak di awal.

**Perbaikan:** ambil id dari path dan `driver_id` dari body JSON. Tolak dengan 400 kalau parsing gagal atau nilainya ≤ 0. Di dalam
transaksi, `SELECT status FROM shipments WHERE id = $1 FOR UPDATE`: 404 kalau tidak ada, 409 kalau status tidak boleh di-assign.
Driver tidak ada → 404/422.

## 6. `rows` tidak ditutup dan `rows.Err()` tidak dicek (baris 35–51)

**Kenapa berbahaya:** di setiap `return` lebih awal (misalnya error scan pada no. 4), koneksi milik `rows` tidak dikembalikan.
Ini bocor koneksi yang sama seperti no. 2. **Terbukti:** setelah satu `GET /shipments` yang error, `InUse` tetap 1.
Tanpa `rows.Err()`, error di tengah iterasi (koneksi putus) membuat client menerima daftar **terpotong dengan status 200**.

**Perbaikan:** `defer rows.Close()` tepat setelah `Query`, dan cek `rows.Err()` setelah loop.

## 7. N+1 query, dengan error yang diabaikan (baris 48–49)

Untuk setiap baris, ada satu query tambahan untuk nama driver. 1.000 shipment berarti 1.001 query. Query itu juga dijalankan saat
`rows` masih terbuka, jadi setiap request memegang 2 koneksi sekaligus. Dengan pool kecil dan beban tinggi, ini mempercepat pool habis.
Error `Scan` diabaikan, jadi kegagalan database tampil diam-diam sebagai `driver_name: ""`.

**Perbaikan:** satu query dengan `LEFT JOIN drivers d ON d.id = s.driver_id`.

## 8. Tidak ada pagination atau `LIMIT` (baris 30)

**Skenario:** di produksi tabel ini bisa berisi jutaan baris. Satu `GET /shipments` memuat semuanya ke memori dan meng-encode-nya
ke JSON. Itu bisa membuat proses kehabisan memori, membanjiri database, dan menahan koneksi lama.

**Perbaikan:** `limit` (default 20, maksimal 100) dan `page`/cursor, ditambah `ORDER BY` yang stabil (misalnya `id DESC`).

## 9. Pesan error internal dikirim ke client (semua `http.Error(w, err.Error(), 500)`)

Client menerima teks error Postgres apa adanya, misalnya `relation "shipment_events" does not exist (SQLSTATE 42P01)`. Itu membuka
nama tabel, kolom, dan struktur query. Dikombinasikan dengan no. 1, ini sangat membantu penyerang.

**Perbaikan:** log error lengkap di server, kirim pesan umum dengan kode error yang stabil ke client.

## 10. Tidak memakai `r.Context()` dan tidak ada timeout

`Query`, `QueryRow`, dan `Begin` tanpa context tetap berjalan walaupun client sudah memutus koneksi, dan bisa menggantung selamanya
kalau database lambat. **Perbaikan:** `QueryContext`/`BeginTx` dengan `r.Context()`, plus timeout di level server atau context.

## 11. Kontrak response tidak rapi

- Hasil kosong di-encode sebagai `null`, bukan `[]`, karena `var result []shipmentView` bernilai nil.
- Tidak ada `Content-Type: application/json`. Error dikirim sebagai teks biasa, assign sukses mengirim `"ok"` teks.
- "Driver penuh" memakai **400**, padahal request-nya valid. Lebih tepat **409 Conflict**.
- Error dari `json.Encode` diabaikan.
- Riwayat assign hanya disimpan sebagai teks bebas (`note`), sehingga tidak bisa di-query (driver lama, driver baru).

## 12. Tidak ada test otomatis

"Sudah dites manual" tidak menangkap no. 3 dan no. 4. Minimal perlu test untuk: assign bersamaan pada driver dengan 4 shipment aktif,
list dengan shipment tanpa driver, dan input status yang tidak valid.

---

## Keputusan: **Block**

Saya **block** PR ini, bukan sekadar *request changes*. No. 1 adalah celah keamanan yang bisa dieksploitasi siapa pun yang bisa
memanggil API, dan no. 2 bisa mematikan seluruh service setelah beberapa error saja. Selain itu, aturan bisnis utama PR ini
(maksimal 5 shipment per driver) tidak benar-benar dijaga (no. 3), dan endpoint list langsung gagal begitu ada shipment baru tanpa
driver (no. 4). Klaim "sudah dites manual, jalan lancar" tidak sesuai dengan perilaku kode pada data yang realistis. Masalahnya
bukan gaya penulisan, tetapi kebenaran dan keamanan, jadi PR ini tidak boleh masuk production dalam bentuk sekarang. Saya siap
pairing untuk perbaikannya: no. 1–6 bisa selesai dalam satu revisi, dengan test untuk no. 3 dan no. 4 sebagai syarat merge.
