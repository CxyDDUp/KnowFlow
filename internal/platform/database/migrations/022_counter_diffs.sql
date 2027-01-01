CREATE TABLE counter_diffs (
 run_id BIGINT NOT NULL,
 article_id BIGINT NOT NULL,
 version BIGINT NOT NULL,
 expected JSON NOT NULL,
 observed JSON,
 bitmap_errors JSON NOT NULL,
 result VARCHAR(24) NOT NULL,
 PRIMARY KEY(run_id,article_id),
 FOREIGN KEY(run_id) REFERENCES rebuild_runs(id)
) ENGINE=InnoDB;
