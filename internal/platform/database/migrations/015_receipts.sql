CREATE TABLE event_receipts (
 consumer VARCHAR(64) NOT NULL,
 event_id BIGINT NOT NULL,
 processed_at DATETIME(6) NOT NULL,
 PRIMARY KEY(consumer,event_id)
) ENGINE=InnoDB;
