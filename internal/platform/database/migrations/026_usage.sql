CREATE TABLE model_usage (
 day_utc DATE PRIMARY KEY,
 reserved_tokens BIGINT NOT NULL,
 input_tokens BIGINT NOT NULL DEFAULT 0,
 output_tokens BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB;
