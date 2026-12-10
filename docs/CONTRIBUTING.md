# Contributing to ARVEDEPLOY

## 1. Sebelum mulai
Baca README, PRD, SPEC, ARCHITECTURE, dan SECURITY. Untuk perubahan besar, buat issue/design note terlebih dahulu.

## 2. Development principles
- Utamakan solusi sederhana dan ringan.
- Jangan menambahkan dependency runtime tanpa alasan dan analisis resource.
- Jangan mengubah kontrak API/database tanpa migration dan catatan kompatibilitas.
- Jangan melemahkan kontrol keamanan untuk mempermudah development.
- Jangan commit secret, `.env`, dump database, binary hasil build, atau data VPS.

## 3. Pull request
Sertakan:
- Tujuan dan ringkasan perubahan.
- Komponen/API/schema yang berubah.
- Risiko keamanan dan resource.
- Test yang dijalankan beserta hasilnya.
- Screenshot untuk perubahan dashboard bila relevan.
- Langkah upgrade/rollback bila menyentuh deployment atau database.

## 4. Quality gates
- Format dan lint lulus.
- Unit dan integration test relevan lulus.
- Dependency/security scan diperiksa.
- Tidak ada credential atau data pribadi.
- Dokumentasi diperbarui.
- Perubahan installer diuji pada VM/VPS bersih dan skenario rerun/failure.

## 5. Commit convention
Gunakan pesan singkat dan jelas, misalnya:
- `feat(deploy): add static release activation`
- `fix(webhook): reject duplicate delivery`
- `docs(installer): clarify DNS and TLS prerequisites`

## 6. Security issues
Jangan membuat issue publik untuk kerentanan yang dapat dieksploitasi. Hubungi security contact maintainer secara privat. Security contact harus ditambahkan sebelum repository dibuka untuk publik.

## 7. License
Kontribusi tunduk pada lisensi repository yang dipilih maintainer. Jangan menambahkan dependency atau aset yang lisensinya tidak kompatibel.
