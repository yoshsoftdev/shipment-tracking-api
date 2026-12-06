# Bagian C — Laporan MIS

Dijalankan di PostgreSQL 16 (database `mis`, dimuat otomatis dari `schema.sql` + `seed.sql` oleh `make db`; buka dengan `make mis`).

Prinsip yang dipakai kedua laporan:

- **Bulan dihitung dalam WIB.** `delivered_at` disimpan UTC, jadi diubah dulu dengan `delivered_at AT TIME ZONE 'Asia/Jakarta'`
  sebelum diambil bulannya. Tanpa itu, shipment #9 (delivered `2026-10-31 17:30 UTC` = `2026-11-01 00:30 WIB`) salah masuk Oktober.
  `AT TIME ZONE` dipakai secara eksplisit supaya hasilnya tidak bergantung pada setting `TimeZone` sesi/server.
- **Hanya shipment yang benar-benar delivered:** `status = 'delivered' AND delivered_at IS NOT NULL`.

## 1. On-time delivery per rute per bulan

```sql
SELECT origin,
       destination,
       to_char(delivered_at AT TIME ZONE 'Asia/Jakarta', 'YYYY-MM') AS bulan_wib,
       COUNT(*)                                                    AS delivered,
       COUNT(*) FILTER (WHERE delivered_at <= promised_at)         AS tepat_waktu,
       ROUND(100.0 * COUNT(*) FILTER (WHERE delivered_at <= promised_at) / COUNT(*), 1) AS persen_tepat_waktu
FROM shipments
WHERE status = 'delivered'
  AND delivered_at IS NOT NULL
GROUP BY origin, destination, bulan_wib
ORDER BY bulan_wib, origin, destination;
```

Hasil dari seed:

| origin | destination | bulan_wib | delivered | tepat_waktu | persen |
|---|---|---|---|---|---|
| Jakarta | Bandung | 2026-10 | 3 | 2 | 66.7 |
| Jakarta | Surabaya | 2026-10 | 2 | 1 | 50.0 |
| Surabaya | Jakarta | 2026-10 | 1 | 1 | 100.0 |
| Jakarta | Bandung | 2026-11 | 3 | 3 | 100.0 |
| Jakarta | Surabaya | 2026-11 | 3 | 2 | 66.7 |
| Surabaya | Jakarta | 2026-11 | 2 | 1 | 50.0 |

Catatan:
- `100.0 *` membuat pembagian bertipe numeric. Tanpa itu `COUNT/COUNT` adalah pembagian integer (2/3 = 0).
- `delivered_at <= promised_at` sesuai definisi soal, jadi tepat di menit janji (#3: `10:00 = 10:00`) dihitung tepat waktu.
- Pembagi `COUNT(*)` tidak mungkin 0, karena setiap grup minimal berisi satu baris.
- Shipment #9 masuk **November** dan tepat waktu (promised `2026-11-01 10:00 UTC`).

## 2. Driver terbaik per bulan (peringkat 1 dan 2, yang seri ikut)

```sql
WITH per_driver AS (
    SELECT to_char(s.delivered_at AT TIME ZONE 'Asia/Jakarta', 'YYYY-MM') AS bulan_wib,
           s.driver_id,
           d.name,
           COUNT(*) AS delivered
    FROM shipments s
    JOIN drivers d ON d.id = s.driver_id
    WHERE s.status = 'delivered'
      AND s.delivered_at IS NOT NULL
    GROUP BY bulan_wib, s.driver_id, d.name
),
ranked AS (
    SELECT *, DENSE_RANK() OVER (PARTITION BY bulan_wib ORDER BY delivered DESC) AS peringkat
    FROM per_driver
)
SELECT bulan_wib, peringkat, driver_id, name, delivered
FROM ranked
WHERE peringkat <= 2
ORDER BY bulan_wib, peringkat, driver_id;
```

Hasil dari seed:

| bulan_wib | peringkat | driver | delivered |
|---|---|---|---|
| 2026-10 | 1 | DM-Andi (1) | 2 |
| 2026-10 | 1 | DM-Budi (2) | 2 |
| 2026-10 | 2 | DM-Citra (3) | 1 |
| 2026-10 | 2 | DM-Dewi (4) | 1 |
| 2026-11 | 1 | DM-Andi (1) | 2 |
| 2026-11 | 1 | DM-Citra (3) | 2 |
| 2026-11 | 1 | DM-Dewi (4) | 2 |
| 2026-11 | 2 | DM-Budi (2) | 1 |
| 2026-11 | 2 | DM-Eko (5) | 1 |

**Kenapa `DENSE_RANK`, bukan `RANK` atau `ROW_NUMBER`:**
- `ROW_NUMBER` memotong driver yang seri secara acak, padahal soal minta semua yang seri tampil.
- `RANK` melompati nomor setelah seri. Di Oktober dua driver seri di peringkat 1, sehingga peringkat berikutnya menjadi **3**.
  Di November tiga driver seri, sehingga berikutnya **4**. Dengan `RANK`, filter `<= 2` tidak menampilkan peringkat 2 sama sekali.
- **Asumsi:** "peringkat 2" berarti jumlah delivered tertinggi kedua (`DENSE_RANK`). Kalau manajemen ternyata maksudnya posisi
  ala olahraga (`RANK`), cukup ganti fungsinya. Hasil keduanya berbeda untuk data ini, jadi definisi ini perlu dikonfirmasi.
- `JOIN drivers` (inner) sengaja dipakai: shipment tanpa driver tidak punya peringkat.

## 3. Pertanyaan

### Shipment mana yang dikeluarkan, dan kenapa?

| Shipment | Status | Alasan |
|---|---|---|
| #6 | cancelled | Tidak pernah dikirim, jadi tidak bisa tepat atau terlambat. |
| #8 | in_transit | Belum sampai, `delivered_at` NULL, tidak punya bulan delivered. |
| #17 | picked_up | Belum sampai. |
| #18 | created | Belum sampai dan belum punya driver. |

Juga dijaga dengan filter `delivered_at IS NOT NULL`: data kotor berstatus `delivered` tanpa waktu sampai. Seed saat ini bersih
(14 delivered, semua punya `delivered_at` dan driver; tidak ada `delivered_at < created_at`), tapi data produksi bisa tidak.

**Catatan untuk manajemen:** #8 dijanjikan tiba `2026-10-30` dan sampai sekarang masih `in_transit`. Karena metrik on-time hanya
menghitung yang sudah delivered, shipment yang sangat terlambat dan belum sampai **tidak menurunkan** persentase. Angka on-time bisa
terlihat lebih baik dari kenyataan. Saran: tambahkan metrik terpisah "overdue": belum delivered dan `promised_at < now()`.

### Index untuk 50 juta baris

```sql
CREATE INDEX idx_shipments_delivered_report ON shipments (delivered_at)
    INCLUDE (origin, destination, promised_at, driver_id)
    WHERE status = 'delivered';
```

- **Partial (`WHERE status = 'delivered'`)**: kedua laporan hanya membaca shipment delivered, jadi baris lain tidak ikut masuk index.
  Index lebih kecil dan lebih cepat.
- **Key `delivered_at`**: laporan rutin dijalankan per bulan, jadi yang dibaca hanya rentang satu bulan, bukan seluruh tabel.
- **`INCLUDE (...)`**: semua kolom yang dipakai laporan ada di index, sehingga Postgres bisa melakukan *index-only scan* tanpa membuka tabel.
  Ini sudah saya cek dengan `EXPLAIN`.

Syaratnya, filter bulan **harus berupa rentang pada kolom aslinya**. Batas bulan WIB diubah ke UTC, bukan kolomnya yang dibungkus fungsi:

```sql
WHERE status = 'delivered'
  AND delivered_at >= TIMESTAMP '2026-10-01' AT TIME ZONE 'Asia/Jakarta'   -- = 2026-09-30 17:00 UTC
  AND delivered_at <  TIMESTAMP '2026-11-01' AT TIME ZONE 'Asia/Jakarta'   -- = 2026-10-31 17:00 UTC
```

`EXPLAIN` menunjukkan rentang ini menjadi `Index Cond` (hanya membaca satu bulan). Sebaliknya,
`WHERE to_char(delivered_at AT TIME ZONE 'Asia/Jakarta', 'YYYY-MM') = '2026-10'` hanya menjadi `Filter`, sehingga seluruh index
tetap dibaca. Untuk laporan bulanan, query di atas cukup ditambah rentang ini.

Kalau laporan harus mencakup banyak bulan sekaligus di 50 juta baris, langkah berikutnya adalah tabel ringkasan bulanan
(atau materialized view) yang diisi saat bulan ditutup, dan partisi `shipments` per bulan.

### "Angka Oktober berubah setelah 1 November", apa penyebabnya?

Kemungkinan penyebab:

1. **Data terlambat masuk (paling mungkin).** Shipment yang sampai di bulan Oktober baru ditandai `delivered` oleh driver atau admin
   setelah 1 November, dengan `delivered_at` diisi waktu sampai yang sebenarnya (Oktober). Laporan yang dijalankan ulang kemudian
   ikut menghitungnya. Contoh di seed: #8 masih `in_transit` dengan janji 30 Oktober. Kalau nanti dicatat delivered dengan tanggal
   Oktober, angka Oktober akan berubah.
2. **Data dikoreksi.** Status atau `delivered_at`/`promised_at` diubah belakangan, misalnya delivered dibatalkan, atau jam sampai diperbaiki.
3. **Batas bulan dan zona waktu.** Laporan pertama dibuat sebelum bulan WIB benar-benar selesai, atau memakai bulan UTC
   (tanggal 31 Okt 17:00–23:59 UTC sudah 1 Nov WIB). Contohnya #9: ikut Oktober kalau memakai UTC, ikut November kalau memakai WIB.
   Jika versi laporan pernah berganti dari UTC ke WIB (atau sebaliknya), angka Oktober ikut bergeser.

Cara memastikannya:

- Simpan **daftar `id` shipment** di laporan lama dan laporan baru, lalu bandingkan baris mana yang bertambah, hilang, atau berubah.
- Untuk baris yang berbeda, cek **kapan datanya diubah**. Tabel ini tidak punya `updated_at` atau riwayat, jadi perlu dicek dari log
  aplikasi, audit trail, atau tabel riwayat status. API di Bagian A menyimpan riwayat di `shipment_status_history.changed_at`.
  Kalau `changed_at` setelah 1 November tetapi `delivered_at` di Oktober, penyebabnya data terlambat masuk.
- Jalankan query dengan bulan UTC dan bulan WIB untuk Oktober. Kalau hasilnya sama dengan dua versi laporan, penyebabnya zona waktu.

Pencegahan: tambahkan kolom waktu pencatatan (`recorded_at`/`updated_at`), simpan *snapshot* laporan saat bulan ditutup
(misalnya tanggal 3 bulan berikutnya), dan tampilkan koreksi sesudahnya sebagai revisi yang jelas, bukan angka yang berubah diam-diam.
