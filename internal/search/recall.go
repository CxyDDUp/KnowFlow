package search

import (
	"context"
	"encoding/json"
)

type Evidence struct {
	Raw   json.RawMessage `json:"_source"`
	Score float64         `json:"_score"`
}

// Recall executes independent lexical and vector retrieval with the same
// hard article and version filter. Neither query can widen its own scope.
func (s Store) Recall(ctx context.Context, id string, version int64, question string, vector []float32) ([2][]Evidence, error) {
	var result [2][]Evidence
	filter := obj{"bool": obj{"filter": []obj{{"term": obj{"article_id": id}}, {"term": obj{"version": version}}}}}
	for index := range result {
		body := obj{"size": 12, "_source": obj{"excludes": []string{"vector"}}}
		if index == 0 {
			body["query"] = obj{"bool": obj{"filter": filter, "must": obj{"multi_match": obj{"query": question, "fields": []string{"heading^2", "text"}}}}}
		} else {
			body["knn"] = obj{"field": "vector", "query_vector": vector, "k": 12, "num_candidates": 60, "filter": filter}
		}
		var response struct {
			Hits struct {
				Items []Evidence `json:"hits"`
			} `json:"hits"`
			Shards   struct{ Failed int } `json:"_shards"`
			TimedOut bool                 `json:"timed_out"`
		}
		if err := s.request(ctx, "POST", "/"+chunks+"/_search", body, &response); err != nil {
			return result, err
		}
		if response.TimedOut || response.Shards.Failed > 0 {
			return result, Unavailable
		}
		result[index] = response.Hits.Items
	}
	return result, nil
}
