CREATE TABLE article_operations (
  article_id BIGINT NOT NULL,
  operation_id VARBINARY(80) NOT NULL,
  digest BINARY(32) NOT NULL,
  result JSON NOT NULL,
  PRIMARY KEY(article_id,operation_id),
  FOREIGN KEY(article_id) REFERENCES articles(id)
) ENGINE=InnoDB;
