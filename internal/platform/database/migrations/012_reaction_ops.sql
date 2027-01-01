CREATE TABLE reaction_ops (
 user_id BIGINT UNSIGNED NOT NULL,
 operation_id VARBINARY(80) NOT NULL,
 article_id BIGINT NOT NULL,
 kind ENUM('like','favorite') NOT NULL,
 version BIGINT UNSIGNED NOT NULL,
 active BOOLEAN NOT NULL,
 event_id BIGINT NOT NULL UNIQUE,
 trace_id VARCHAR(64) NOT NULL,
 status ENUM('unconfirmed','queued','applied','superseded','failed') NOT NULL,
 created_at DATETIME(6) NOT NULL,
 PRIMARY KEY(user_id,operation_id),
 UNIQUE (user_id,article_id,kind,version),
 INDEX(status,created_at)
) ENGINE=InnoDB;
