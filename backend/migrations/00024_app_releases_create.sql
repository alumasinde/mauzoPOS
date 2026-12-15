-- +goose Up
-- POS (Windows till) releases. The platform publishes a build per channel;
-- tills learn about it from their heartbeat and show an update notice. A
-- release can mark older versions as unsupported (min_supported), which
-- turns the notice into a required update.
CREATE TABLE app_releases (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    version       VARCHAR(40)     NOT NULL,           -- semantic version, e.g. 1.4.2
    channel       VARCHAR(20)     NOT NULL DEFAULT 'stable', -- stable | beta
    download_url  VARCHAR(500)    NOT NULL,           -- https installer location
    sha256        CHAR(64)        NOT NULL DEFAULT '', -- installer checksum shown to the installer
    notes         TEXT            NULL,
    min_supported VARCHAR(40)     NULL,               -- tills below this must update
    status        VARCHAR(20)     NOT NULL DEFAULT 'published', -- published | withdrawn
    created_by    BIGINT UNSIGNED NULL,
    created_at    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_app_releases_version (channel, version),
    KEY ix_app_releases_channel (channel, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE IF EXISTS app_releases;
