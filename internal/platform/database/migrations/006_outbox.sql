CREATE TABLE outbox (
  id BIGINT PRIMARY KEY,
  aggregatetype VARCHAR(48) NOT NULL,
  aggregateid VARCHAR(128) NOT NULL,
  type VARCHAR(64) NOT NULL,
  version BIGINT NOT NULL,
  payload JSON NOT NULL,
  trace_id VARCHAR(64) NOT NULL,
  created_at DATETIME(6) NOT NULL,
  INDEX(aggregatetype, aggregateid, version),
  INDEX(created_at,id)
) ENGINE=InnoDB;
