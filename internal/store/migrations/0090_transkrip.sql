-- +goose Up
-- Transkrip video (M3, KONSEP §7 langkah 7): subtitle yt-dlp dulu, kalau tidak ada whisper-server.
-- Satu baris per post video (YouTube/TikTok). Teksnya disimpan sebagai post anak (platform sama,
-- native_id '<id video>#transkrip', parent_pk = video, text_origin 'subtitle'|'transcript') sehingga ikut
-- FTS (posts.tsv), MinHash, geoparse, dan antrean sentimen/NER seperti post lain; media.transcript_post_pk
-- menunjuk ke post itu. Status non-'ok' mencatat alasan tidak ada transkrip agar job idempoten (tidak
-- mengunduh ulang video yang terlalu panjang/privat).
CREATE TABLE transcripts (
  post_pk            bigint PRIMARY KEY REFERENCES posts(post_pk) ON DELETE CASCADE,
  transcript_post_pk bigint REFERENCES posts(post_pk) ON DELETE SET NULL,
  status        text NOT NULL CHECK (status IN ('ok','perlu_whisper','terlalu_panjang','tidak_tersedia','kosong','gagal')),
  source        text CHECK (source IN ('subtitle_manual','subtitle_auto','whisper')),
  lang          text,
  model         text NOT NULL DEFAULT '',  -- whisper: berkas model GGML; subtitle_auto: 'youtube-asr'; manual: ''
  model_version text NOT NULL DEFAULT '',  -- whisper: versi whisper.cpp + revisi HF model
  duration_s    integer,                   -- durasi video menurut yt-dlp
  chars         integer NOT NULL DEFAULT 0,
  error         text,
  attempts      integer NOT NULL DEFAULT 0,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  CHECK (status <> 'ok' OR source IS NOT NULL)
);
CREATE INDEX transcripts_status_idx ON transcripts(status) WHERE status <> 'ok';
CREATE INDEX transcripts_tpost_idx ON transcripts(transcript_post_pk);

-- +goose Down
DROP TABLE IF EXISTS transcripts;
