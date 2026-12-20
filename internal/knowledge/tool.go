package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"cyberstrike-ai/internal/knowledge/taxonomy"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
	"cyberstrike-ai/internal/promptguard"

	"go.uber.org/zap"
)

// RegisterKnowledgeTool registers knowledge retrieval tools with the MCP server
func RegisterKnowledgeTool(
	mcpServer *mcp.Server,
	retriever *Retriever,
	manager *Manager,
	logger *zap.Logger,
) {
	RegisterTaxonomyTool(mcpServer, logger)

	// Register the first tool: list all available risk types
	listRiskTypesTool := mcp.Tool{
		Name:             builtin.ToolListKnowledgeRiskTypes,
		Description:      "List all available risk types (risk_type) in the knowledge base. Before searching the knowledge base, call this tool to get the available risk types, then use the correct risk type for precise search, which greatly reduces retrieval time and improves retrieval accuracy.",
		ShortDescription: "List all available risk types in the knowledge base",
		InputSchema: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
			"required":   []string{},
		},
	}

	listRiskTypesHandler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		categories, err := manager.GetCategories()
		if err != nil {
			logger.Error("Failed to list risk types", zap.Error(err))
			return &mcp.ToolResult{
				Content: []mcp.Content{
					{
						Type: "text",
						Text: fmt.Sprintf("failed to list risk types: %v", err),
					},
				},
				IsError: true,
			}, nil
		}

		if len(categories) == 0 {
			return &mcp.ToolResult{
				Content: []mcp.Content{
					{
						Type: "text",
						Text: "No risk types are available in the knowledge base.",
					},
				},
			}, nil
		}

		var resultText strings.Builder
		resultText.WriteString(fmt.Sprintf("There are %d risk types in the knowledge base:\n\n", len(categories)))
		for i, category := range categories {
			resultText.WriteString(fmt.Sprintf("%d. %s\n", i+1, category))
		}
		resultText.WriteString("\nTip: when calling the " + builtin.ToolSearchKnowledgeBase + " tool, use one of the risk types above as the risk_type parameter to narrow the search scope and improve retrieval efficiency.")

		return &mcp.ToolResult{
			Content: []mcp.Content{
				{
					Type: "text",
					Text: resultText.String(),
				},
			},
		}, nil
	}

	mcpServer.RegisterTool(listRiskTypesTool, listRiskTypesHandler)
	logger.Debug("Risk type list tool registered", zap.String("toolName", listRiskTypesTool.Name))

	// Register the second tool: search the knowledge base (keeping existing behavior)
	searchTool := mcp.Tool{
		Name:             builtin.ToolSearchKnowledgeBase,
		Description:      "Search the knowledge base for relevant security knowledge. Use this tool when you need to learn about a specific vulnerability type, attack technique, detection method, or other security topic. It retrieves via vector embeddings and cosine similarity (consistent with the Agent retriever semantics). Tip: before searching, call the " + builtin.ToolListKnowledgeRiskTypes + " tool to get available risk types, then use the correct risk_type parameter for precise search to greatly reduce retrieval time.",
		ShortDescription: "Search security knowledge in the knowledge base (vector semantic retrieval)",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"query": map[string]interface{}{
					"type":        "string",
					"description": "Search query describing the security knowledge topic you want to learn about",
				},
				"risk_type": map[string]interface{}{
					"type":        "string",
					"description": "Optional: specify a risk type (such as SQL injection, XSS, file upload, etc.). For best results, call the " + builtin.ToolListKnowledgeRiskTypes + " tool first to get available risk types, then use the correct risk type for precise search to greatly reduce retrieval time. If omitted, all types are searched.",
				},
			},
			"required": []string{"query"},
		},
	}

	searchHandler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		query, ok := args["query"].(string)
		if !ok || query == "" {
			return &mcp.ToolResult{
				Content: []mcp.Content{
					{
						Type: "text",
						Text: "Error: query parameter must not be empty",
					},
				},
				IsError: true,
			}, nil
		}

		riskType := ""
		if rt, ok := args["risk_type"].(string); ok && rt != "" {
			riskType = rt
		}

		logger.Info("Running knowledge base retrieval",
			zap.String("query", query),
			zap.String("riskType", riskType),
		)

		// Retrieval goes through Retriever.Search → VectorRetriever (Agent retriever semantics).
		searchReq := &SearchRequest{
			Query:    query,
			RiskType: riskType,
			TopK:     5,
		}

		results, err := retriever.Search(ctx, searchReq)
		if err != nil {
			logger.Error("Knowledge base retrieval failed", zap.Error(err))
			return &mcp.ToolResult{
				Content: []mcp.Content{
					{
						Type: "text",
						Text: fmt.Sprintf("retrieval failed: %v", err),
					},
				},
				IsError: true,
			}, nil
		}

		if len(results) == 0 {
			return &mcp.ToolResult{
				Content: []mcp.Content{
					{
						Type: "text",
						Text: fmt.Sprintf("No knowledge related to query '%s' was found. Suggestions:\n1. Try different keywords\n2. Check whether the risk type is correct\n3. Confirm that the knowledge base contains relevant content", query),
					},
				},
			}, nil
		}

		// Format results
		var resultText strings.Builder

		// Sort by cosine similarity (Score) descending
		sort.Slice(results, func(i, j int) bool {
			return results[i].Score > results[j].Score
		})

		// Group results by document to better present context
		type itemGroup struct {
			itemID   string
			results  []*RetrievalResult
			maxScore float64 // highest similarity among the document's chunks
		}
		itemGroups := make([]*itemGroup, 0)
		itemMap := make(map[string]*itemGroup)

		for _, result := range results {
			itemID := result.Item.ID
			group, exists := itemMap[itemID]
			if !exists {
				group = &itemGroup{
					itemID:   itemID,
					results:  make([]*RetrievalResult, 0),
					maxScore: result.Score,
				}
				itemMap[itemID] = group
				itemGroups = append(itemGroups, group)
			}
			group.results = append(group.results, result)
			if result.Score > group.maxScore {
				group.maxScore = result.Score
			}
		}

		// Sort by highest similarity within each document
		sort.Slice(itemGroups, func(i, j int) bool {
			return itemGroups[i].maxScore > itemGroups[j].maxScore
		})

		// Collect retrieved knowledge item IDs (for logging)
		retrievedItemIDs := make([]string, 0, len(itemGroups))

		resultText.WriteString(fmt.Sprintf("Found %d relevant knowledge snippets:\n\n", len(results)))

		resultIndex := 1
		for _, group := range itemGroups {
			itemResults := group.results
			mainResult := itemResults[0]
			maxScore := mainResult.Score
			for _, result := range itemResults {
				if result.Score > maxScore {
					maxScore = result.Score
					mainResult = result
				}
			}

			// Sort by chunk_index to preserve logical reading order (the document's original order)
			sort.Slice(itemResults, func(i, j int) bool {
				return itemResults[i].Chunk.ChunkIndex < itemResults[j].Chunk.ChunkIndex
			})

			resultText.WriteString(fmt.Sprintf("--- Result %d (similarity: %.2f%%) ---\n",
				resultIndex, mainResult.Similarity*100))
			resultText.WriteString(fmt.Sprintf("Source: [%s] %s (ID: %s)\n", mainResult.Item.Category, mainResult.Item.Title, mainResult.Item.ID))

			// Show all chunks in logical order (including the primary result and expanded chunks)
			if len(itemResults) == 1 {
				// Single chunk: display directly
				resultText.WriteString(fmt.Sprintf("Content:\n%s\n", mainResult.Chunk.ChunkText))
			} else {
				// Multiple chunks: display in logical order
				resultText.WriteString("Content chunks (in document order):\n")
				for i, result := range itemResults {
					// Mark the primary result
					marker := ""
					if result.Chunk.ID == mainResult.Chunk.ID {
						marker = " [primary match]"
					}
					resultText.WriteString(fmt.Sprintf("  [Chunk %d%s]\n%s\n", i+1, marker, result.Chunk.ChunkText))
				}
			}
			resultText.WriteString("\n")

			if !contains(retrievedItemIDs, group.itemID) {
				retrievedItemIDs = append(retrievedItemIDs, group.itemID)
			}
			resultIndex++
		}

		// Append metadata at the end of the results (JSON format, used to extract knowledge item IDs)
		// Use a special marker so AI reading of results is unaffected
		if len(retrievedItemIDs) > 0 {
			metadataJSON, _ := json.Marshal(map[string]interface{}{
				"_metadata": map[string]interface{}{
					"retrievedItemIDs": retrievedItemIDs,
				},
			})
			resultText.WriteString(fmt.Sprintf("\n<!-- METADATA: %s -->", string(metadataJSON)))
		}

		// Record retrieval log (asynchronous, non-blocking)
		// Note: conversationID and messageID are not available here and must be recorded at the Agent layer
		// Actual log recording should be done in the Agent's progressCallback

		return &mcp.ToolResult{
			Content: []mcp.Content{
				{
					Type: "text",
					Text: resultText.String(),
				},
			},
		}, nil
	}

	mcpServer.RegisterTool(searchTool, searchHandler)
	logger.Debug("Knowledge retrieval tool registered", zap.String("toolName", searchTool.Name))
}

// RegisterTaxonomyTool is independent of vector search and its configuration.
func RegisterTaxonomyTool(server *mcp.Server, logger *zap.Logger) {
	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolLookupSecurityTaxonomy,
		Description:      "Look up WSTG, CWE, or MITRE ATT&CK taxonomy IDs and summaries offline for tagging and verifying reports.",
		ShortDescription: "Look up security taxonomy IDs and summaries",
		Annotations:      map[string]bool{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"source": map[string]any{"type": "string", "enum": []string{"wstg", "cwe", "attack"}},
				"query":  map[string]any{"type": "string", "description": "Exact ID or space-separated keywords"},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 20, "default": 5},
			},
			"required": []string{"source", "query"},
		},
	}, func(_ context.Context, args map[string]any) (*mcp.ToolResult, error) {
		result := func(text string, isError bool) *mcp.ToolResult {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: text}}, IsError: isError}
		}
		source, _ := args["source"].(string)
		source = strings.ToLower(strings.TrimSpace(source))
		if source != "wstg" && source != "cwe" && source != "attack" {
			return result("source must be wstg, cwe, or attack.", true), nil
		}
		query, _ := args["query"].(string)
		if strings.TrimSpace(query) == "" {
			return result("query must not be empty.", true), nil
		}
		pack, err := taxonomy.Default()
		if err != nil {
			logger.Error("Failed to load offline taxonomy", zap.Error(err))
			return result("Offline taxonomy is temporarily unavailable.", true), nil
		}
		var limit int
		switch n := args["limit"].(type) {
		case float64:
			if n > 0 {
				limit = int(min(n, 20))
			}
		case int:
			limit = n
		}
		entries := pack.Search(source, query, limit)
		if len(entries) == 0 {
			return result("No matching taxonomy entries.", false), nil
		}
		var body strings.Builder
		for _, entry := range entries {
			fmt.Fprintf(&body, "- %s · %s\n  %s\n", entry.ID, entry.Title, entry.Summary)
		}
		env := promptguard.NewEnvelope()
		return result(env.Intro()+"\n"+env.Wrap("security_taxonomy", strings.TrimSpace(body.String())), false), nil
	})
}

// contains checks whether a slice contains an item
func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

// GetRetrievalMetadata extracts retrieval metadata from tool arguments (for logging)
func GetRetrievalMetadata(args map[string]interface{}) (query string, riskType string) {
	if q, ok := args["query"].(string); ok {
		query = q
	}
	if rt, ok := args["risk_type"].(string); ok {
		riskType = rt
	}
	return
}

// FormatRetrievalResults formats retrieval results as a string (for logging)
func FormatRetrievalResults(results []*RetrievalResult) string {
	if len(results) == 0 {
		return "No related results found"
	}

	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("Retrieved %d results:\n", len(results)))

	itemIDs := make(map[string]bool)
	for i, result := range results {
		builder.WriteString(fmt.Sprintf("%d. [%s] %s (similarity: %.2f%%)\n",
			i+1, result.Item.Category, result.Item.Title, result.Similarity*100))
		itemIDs[result.Item.ID] = true
	}

	// Return the list of knowledge item IDs (JSON format)
	ids := make([]string, 0, len(itemIDs))
	for id := range itemIDs {
		ids = append(ids, id)
	}
	idsJSON, _ := json.Marshal(ids)
	builder.WriteString(fmt.Sprintf("\nRetrieved knowledge item IDs: %s", string(idsJSON)))

	return builder.String()
}
