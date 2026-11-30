# CHECKLIST visual UI (dari referensi-ui, viewport 1536×730)

Sumber: `E:\Superapp\riset-opini-publik\referensi-ui\01-atas-kpi-carousel-rail.jpg`,
`02-grid-kartu-avatar-paginasi.jpg`, `03-grid-kartu-bawah.jpg`. Yang ditiru hanya bahasa visual dan pola
layout — **bukan** logo, maskot harimau, nama, atau ilustrasi pemandangan referensi. Ukuran px adalah
perkiraan dari screenshot (toleransi ±20%). Setiap milestone yang menyentuh UI menilai butir ini
✔ / ✘ / n.a. berdasarkan screenshot E2E (light + dark).

## Kerangka
1. Sidebar kiri mengambang: lebar ~240 px, jarak ~12 px dari tepi kiri/atas/bawah, radius ~22 px, latar putih
   semi-transparan + blur; tinggi penuh viewport dikurangi margin.
2. Blok merek di atas sidebar: logo bulat ~36 px + nama aplikasi tebal (~16 px/700) + subjudul kecil muted
   (~11 px) di bawahnya.
3. Item menu: ikon garis ~18 px + label ~15 px, tinggi baris ~38 px, jarak antar-item seragam.
4. Item menu aktif: latar abu muda (`--sidebar-accent`) radius ~12 px selebar sidebar dalam; ikon (dan teks)
   merah.
5. Bawah sidebar: tombol aksi tata letak (ikon + label; di Opini = "Ciutkan") lalu teks versi kecil muted 2 baris.
6. Header kiri: "Selamat datang," kecil muted (~13 px) di atas judul besar (24 px/800) + subjudul muted (~13 px).
7. Header kanan: deretan tombol bulat kaca ~40 px (notifikasi, refresh, toggle tema) dan satu chip pill
   berlabel (ikon kilat + teks UPPERCASE tebal); jarak antar-tombol ~10 px.
8. Badge notifikasi: pill merah kecil di kanan atas tombol lonceng, teks putih tebal ~10 px ("99+").
9. Latar halaman terang dengan gradasi lembut biru/putih; panel kaca di atasnya terlihat semi-transparan.
10. Grid utama: kolom konten ~2/3 (sekitar 760 px pada 1536) + rail kanan ~1/3 (sekitar 475 px), gutter ~16 px.

## KPI
11. Baris 4 KPI sejajar, tinggi kartu ~92 px, radius ~16 px, panel putih semi-transparan.
12. KPI: ikon ~16 px di dalam kotak bulat ~28 px berwarna lembut (merah muda / biru muda / pink / hijau muda),
    di kiri label.
13. Label KPI UPPERCASE kecil (~12 px/600, letter-spacing lebar) warna muted gelap.
14. Angka KPI besar (~28 px/800) di bawah label, format ringkas Indonesia ("3,4rb", "445,9rb").

## SectionCard + Carousel
15. SectionCard: panel kaca radius ~22 px, padding ~16 px; judul ~18 px/700 + subjudul kecil muted di bawahnya;
    avatar/ikon sumber bulat ~36 px di kiri judul (opsional).
16. Pill "Lihat semua (N)" di kanan judul: latar merah sangat muda (`--accent`), teks merah tua
    (`--accent-foreground`), radius penuh, ~13 px/600.
17. Carousel horizontal: kartu lebar ~156 px dengan jarak ~12 px; kartu terakhir terpotong di tepi kanan
    (menandakan bisa digeser); scrollbar tipis di bawah dengan panah ◂ ▸ di ujung.
18. Thumbnail video vertikal (rasio ~9:16 terpotong ~3:4 di carousel), radius atas ~14 px, cover.
19. Badge platform bulat ~24–28 px di kiri atas thumbnail (lingkaran gelap/putih dengan ikon platform).
20. Badge tanggal di kanan bawah thumbnail: pill gelap semi-transparan (`#0f172acc`), teks putih tebal ~11 px
    ("1 Okt 26").
21. Ikon play bulat (lingkaran garis putih ~40 px) di tengah thumbnail video saat hover/aktif.

## MediaCard (grid)
22. Grid kartu 4 kolom di kolom konten (~175 px per kartu, gap ~10 px), kartu radius ~16 px, latar putih
    semi-transparan, border tipis.
23. Badge views di kanan bawah thumbnail: pill gelap dengan ikon mata + angka ("👁 0").
24. Baris penulis di bawah thumbnail: avatar bulat ~22 px + nama tebal ~13 px (dipotong elipsis) + waktu
    relatif muted rata kanan ("2 jam").
25. Judul/cuplikan maksimal 2 baris dengan elipsis (~13 px), warna teks sekunder.
26. Baris metrik: ikon hati ♡ + angka dan ikon balon komentar + angka, ~12 px muted, jarak ~12 px.
27. Tombol utama merah lebar penuh di bawah kartu: tinggi ~34 px, radius ~10 px, ikon ↗ + label putih tebal
    ("Tonton").
28. Tombol sekunder putih lebar penuh di bawahnya: border tipis, radius ~10 px, ikon + label gelap tebal ~12 px.
29. Kartu tanpa media yang dimuat menampilkan placeholder abu terang polos (bukan gambar rusak).

## Rail kanan
30. Kartu notifikasi: latar putih semi-transparan, radius ~16 px, garis merah kiri 3–4 px setinggi kartu.
31. Isi notifikasi: ikon megafon merah dalam lingkaran merah muda ~28 px, judul tebal UPPERCASE/Title ~14 px,
    isi muted maksimal 2 baris dengan elipsis, meta kecil (~11 px) "Nama · 17.10 · …", tombol × abu di kanan atas.
32. Tumpukan notifikasi dengan jarak ~10 px antar-kartu.
33. Judul seksi rail: garis merah vertikal ~3 px di kiri + judul tebal ~16 px; penghitung muted rata kanan
    ("1180 akun"); deskripsi kecil muted di bawah.
34. AvatarGrid: 6 kolom lingkaran ~44 px (logo atau inisial berwarna solid), label nama ~11 px di bawah
    (dipotong elipsis).
35. Badge jumlah di kanan bawah avatar: pill hitam/gelap, teks putih tebal ~10 px, format ringkas ("2,9rb").
36. Paginasi pill bernomor: lingkaran ~30 px, aktif = latar merah + teks putih, lainnya = putih + teks gelap;
    baris bisa digeser horizontal.

## Umum
37. Font sans geometris (Plus Jakarta Sans), angka tebal; kontras teks kecil memadai di atas panel.
38. Hover kartu: naik ~2 px; tidak ada animasi yang menggeser layout (CLS < 0,05).
39. Tombol mengambang bulat (asisten) di kanan bawah — di Opini **opsional**, hanya bila ada fungsi nyata.
40. Tidak ada aset merek referensi (logo PRI, harimau, "TV Rakyat", pemandangan gunung/matahari).
