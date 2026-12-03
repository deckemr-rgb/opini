-- +goose Up
CREATE TABLE channel_pauses (
    platform text PRIMARY KEY,
    paused_until timestamptz NOT NULL
);

-- +goose Down
DROP TABLE channel_pauses;
