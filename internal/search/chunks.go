package search

import (
	"context"
	"encoding/json"
)

const chunks = "knowflow-chunks-v1"

var chunkMapping = json.RawMessage(`{"settings":{"number_of_shards":1,"number_of_replicas":0},"mappings":{"dynamic":"strict","properties":{"article_id":{"type":"keyword"},"version":{"type":"long"},"number":{"type":"integer"},"start":{"type":"integer"},"end":{"type":"integer"},"heading":{"type":"text","analyzer":"cjk"},"text":{"type":"text","analyzer":"cjk"},"vector":{"type":"dense_vector","dims":384,"index":true,"similarity":"cosine"}}}}`)

func (s Store) IndexChunks(ctx context.Context, data []byte) error {
	if err := s.request(ctx, "HEAD", "/"+chunks, nil, nil); err != nil {
		if err = s.request(ctx, "PUT", "/"+chunks, chunkMapping, nil); err != nil {
			if s.request(ctx, "HEAD", "/"+chunks, nil, nil) != nil {
				return err
			}
		}
	}
	var result struct {
		Errors bool `json:"errors"`
	}
	if err := s.request(ctx, "POST", "/"+chunks+"/_bulk?refresh=wait_for", data, &result); err != nil {
		return err
	}
	if result.Errors {
		return Unavailable
	}
	return nil
}
