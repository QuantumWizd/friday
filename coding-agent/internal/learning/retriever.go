package learning

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

// SimilarTask is a past task retrieved for use as a few-shot example.
type SimilarTask struct {
	Query       string
	PlanSummary string
	Score       float64
}

// Retriever finds similar past tasks using semantic embeddings with a BM25 keyword fallback.
type Retriever struct {
	store      *EmbedStore
	baseURL    string
	httpClient *http.Client
	topN       int
}

// NewRetriever creates a Retriever backed by the given EmbedStore.
// baseURL should point to an OpenAI-compatible embeddings API, e.g. LM Studio's
// "http://localhost:1234/v1".
// topN controls how many similar tasks are returned.
func NewRetriever(store *EmbedStore, baseURL string, topN int) *Retriever {
	if topN <= 0 {
		topN = 3
	}
	if baseURL == "" {
		baseURL = "http://localhost:1234/v1"
	}
	return &Retriever{
		store:      store,
		baseURL:    strings.TrimSuffix(baseURL, "/"),
		httpClient: &http.Client{Timeout: 10 * time.Second},
		topN:       topN,
	}
}

// FindSimilar returns the topN most similar past successful tasks to query.
// It tries semantic embeddings first; if the embeddings server is unavailable it falls back to BM25.
func (r *Retriever) FindSimilar(ctx context.Context, query string) ([]SimilarTask, error) {
	records := r.store.List()
	if len(records) == 0 {
		return nil, nil
	}

	queryVec, err := r.embed(ctx, query)
	if err != nil {
		// Embeddings server unavailable — fall back to keyword BM25 ranking
		return r.bm25Rank(query, records), nil
	}

	type scored struct {
		rec   EmbeddingRecord
		score float64
	}
	var candidates []scored
	for _, rec := range records {
		if len(rec.Vector) == 0 {
			// Record has no vector — use BM25 as fallback for this entry
			candidates = append(candidates, scored{rec, bm25Score(query, rec.Query+" "+rec.PlanSummary)})
		} else {
			candidates = append(candidates, scored{rec, cosineSimilarity(queryVec, rec.Vector)})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})

	n := r.topN
	if n > len(candidates) {
		n = len(candidates)
	}
	out := make([]SimilarTask, n)
	for i := 0; i < n; i++ {
		out[i] = SimilarTask{
			Query:       candidates[i].rec.Query,
			PlanSummary: candidates[i].rec.PlanSummary,
			Score:       candidates[i].score,
		}
	}
	return out, nil
}

// IndexTask embeds the task query and stores it for future retrieval.
func (r *Retriever) IndexTask(ctx context.Context, taskID, query, planSummary string, qualityScore float64) error {
	vec, _ := r.embed(ctx, query) // nil vector is acceptable; BM25 will cover it
	return r.store.Add(EmbeddingRecord{
		TaskID:       taskID,
		Query:        query,
		PlanSummary:  planSummary,
		Vector:       vec,
		QualityScore: qualityScore,
		CreatedAt:    time.Now(),
	})
}

// embed calls an OpenAI-compatible embeddings endpoint (e.g. LM Studio serving
// text-embedding-nomic-embed-text-v1.5) to produce a vector for text.
func (r *Retriever) embed(ctx context.Context, text string) ([]float32, error) {
	body, _ := json.Marshal(map[string]string{
		"model": "text-embedding-nomic-embed-text-v1.5",
		"input": text,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embeddings server unavailable: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	if len(result.Data) == 0 || len(result.Data[0].Embedding) == 0 {
		return nil, fmt.Errorf("empty embedding returned")
	}
	return result.Data[0].Embedding, nil
}

// cosineSimilarity returns the cosine similarity between two vectors.
func cosineSimilarity(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		normA += fa * fa
		normB += fb * fb
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

// bm25Score computes a simple term-frequency overlap score as a BM25 approximation.
func bm25Score(query, doc string) float64 {
	qTerms := strings.Fields(strings.ToLower(query))
	dTerms := strings.Fields(strings.ToLower(doc))
	if len(qTerms) == 0 || len(dTerms) == 0 {
		return 0
	}
	freq := make(map[string]int, len(dTerms))
	for _, t := range dTerms {
		freq[t]++
	}
	var score float64
	for _, t := range qTerms {
		if c := freq[t]; c > 0 {
			// simplified BM25 term score
			score += math.Log(1 + float64(c))
		}
	}
	return score / float64(len(qTerms))
}

// bm25Rank ranks records by BM25 score and returns the topN.
func (r *Retriever) bm25Rank(query string, records []EmbeddingRecord) []SimilarTask {
	type scored struct {
		rec   EmbeddingRecord
		score float64
	}
	candidates := make([]scored, len(records))
	for i, rec := range records {
		candidates[i] = scored{rec, bm25Score(query, rec.Query+" "+rec.PlanSummary)}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})
	n := r.topN
	if n > len(candidates) {
		n = len(candidates)
	}
	out := make([]SimilarTask, n)
	for i := 0; i < n; i++ {
		out[i] = SimilarTask{
			Query:       candidates[i].rec.Query,
			PlanSummary: candidates[i].rec.PlanSummary,
			Score:       candidates[i].score,
		}
	}
	return out
}
