package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/multiagent"

	"go.uber.org/zap"
)

// WireRetrieverPipeline composes query expansion, vector search, reranking and context budgeting.
func WireRetrieverPipeline(ctx context.Context, r *Retriever, oa *config.OpenAIConfig) error {
	if r == nil || oa == nil || r.config == nil {
		return fmt.Errorf("knowledge retrieval configuration is incomplete")
	}
	r.wireOpenAI = oa
	reranker, err := NewHTTPReranker(&r.config.Rerank, oa, r.logger)
	if err != nil {
		return err
	}
	r.SetDocumentReranker(reranker)
	vector := NewVectorRetriever(r)
	maxQueries := r.config.MultiQuery.MaxQueriesEffective()
	if maxQueries == 1 {
		r.pipeline = newKnowledgePipelineRetriever(vector, r)
		return nil
	}

	logger := r.logger
	if logger == nil {
		logger = zap.NewNop()
	}
	mq := &nativeMultiQuery{
		inner:   vector,
		max:     maxQueries,
		oa:      *oa,
		runtime: r.AgentRuntime(),
		logger:  logger,
	}
	r.pipeline = newKnowledgePipelineRetriever(mq, r)
	return nil
}

type nativeMultiQuery struct {
	inner   DocumentRetriever
	max     int
	oa      config.OpenAIConfig
	runtime config.AgentRuntimeConfig
	logger  *zap.Logger
}

func (q *nativeMultiQuery) Retrieve(ctx context.Context, query string, opts ...RetrievalOption) ([]*Document, error) {
	queries := []string{query}
	text, err := multiagent.CompleteTextWithRuntime(ctx, q.runtime, q.oa, multiagent.SingleShot{
		SystemPrompt: fmt.Sprintf("Return only a JSON array containing at most %d alternative search queries for the user's knowledge search. Preserve technical identifiers and the user's language.", q.max-1),
		Message:      query,
	})
	if err == nil {
		text = strings.TrimPrefix(strings.TrimSpace(text), "```json")
		text = strings.TrimPrefix(text, "```")
		text = strings.TrimSuffix(text, "```")
		var generated []string
		if json.Unmarshal([]byte(strings.TrimSpace(text)), &generated) == nil {
			seen := map[string]bool{query: true}
			for _, v := range generated {
				v = strings.TrimSpace(v)
				if v != "" && !seen[v] {
					queries = append(queries, v)
					seen[v] = true
				}
				if len(queries) >= q.max {
					break
				}
			}
		}
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	} else {
		q.logger.Warn("Query expansion failed; using original query", zap.Error(err))
	}
	scores := map[string]float64{}
	docs := map[string]*Document{}
	var order []string
	for _, query := range queries {
		rows, err := q.inner.Retrieve(ctx, query, opts...)
		if err != nil {
			return nil, err
		}
		for rank, d := range rows {
			key := d.ID
			if key == "" {
				key = d.Content
			}
			if _, ok := docs[key]; !ok {
				docs[key] = d
				order = append(order, key)
			}
			scores[key] += 1 / float64(60+rank+1)
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return scores[order[i]] > scores[order[j]] })
	out := make([]*Document, 0, len(order))
	for _, key := range order {
		out = append(out, docs[key])
	}
	return out, nil
}
