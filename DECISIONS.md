# DECISIONS.md

Jawab singkat (3–6 kalimat per poin) dan rujuk ke kodemu (nama file/fungsi).

## 1. Asumsi
Spesifikasi punya bagian yang ambigu/bertentangan. Sebutkan setiap ambiguitas yang kamu temukan
dan asumsi apa yang kamu ambil, beserta alasannya.

## 2. Konkurensi
Dua request `POST /shipments/{id}/assign` untuk driver yang sama, masuk bersamaan, saat driver
sudah memegang 4 shipment aktif. Apa yang terjadi di kodemu, langkah demi langkah? Mekanisme
apa yang mencegah driver mendapat 6 shipment, dan apa kelemahannya?

## 3. Idempotency
Bagaimana kamu menyimpan Idempotency-Key? Apa yang terjadi kalau key yang sama datang dengan
body yang berbeda? Apa yang terjadi kalau dua request dengan key yang sama datang bersamaan?

## 4. Error handling
Pilih satu endpoint. Sebutkan setiap kemungkinan kegagalan di dalamnya, dan HTTP status serta
pesan apa yang dikembalikan untuk masing-masing.

## 5. Pilihan test
Kenapa kamu memilih ketiga test itu? Test apa yang *tidak* kamu tulis padahal penting, dan
kenapa?

## 6. Skala
Jika data shipment menjadi 100x lebih besar dan `GET /shipments` mulai lambat, apa yang pertama
kamu periksa dan ubah? (Sebutkan index/query spesifik untuk skemamu.)

## 7. Yang sengaja dilewati
Apa yang sengaja tidak kamu kerjakan karena keterbatasan waktu, dan apa risikonya di production?

## 8. Penggunaan AI
Bagian mana yang dibantu AI? Satu hal di mana output AI salah/kurang tepat dan kamu koreksi —
apa itu?
