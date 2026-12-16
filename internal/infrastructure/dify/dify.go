// Package dify is a client for the Dify Knowledge (dataset) API.
// Newer Dify versions use hyphenated paths (create-by-text), older ones underscores.
package dify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/nuttapong111/link2doc/internal/domain"
	"github.com/nuttapong111/link2doc/pkg/fdachunk"
)

type Factory struct{}

func (Factory) New(baseURL, apiKey string) domain.DifyClient {
	b := strings.TrimRight(baseURL, "/")
	if !strings.HasSuffix(b, "/v1") {
		b += "/v1"
	}
	return &Client{base: b, key: apiKey, http: &http.Client{Timeout: 2 * time.Minute}}
}

type Client struct {
	base, key string
	http      *http.Client
}

type httpErr struct {
	status int
	msg    string
}

func (e *httpErr) Error() string { return e.msg }

func (c *Client) call(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("เชื่อมต่อ Dify ไม่ได้: %w", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode >= 300 {
		var e struct{ Message, Code string }
		_ = json.Unmarshal(raw, &e)
		msg := e.Message
		if msg == "" {
			msg = e.Code
		}
		if msg == "" {
			msg = string(raw[:min(len(raw), 200)])
		}
		return &httpErr{res.StatusCode, fmt.Sprintf("Dify %d: %s", res.StatusCode, msg)}
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (c *Client) callEither(ctx context.Context, method, hyphen, underscore string, body, out any) error {
	err := c.call(ctx, method, hyphen, body, out)
	if he, ok := err.(*httpErr); ok && (he.status == 404 || he.status == 405) {
		return c.call(ctx, method, underscore, body, out)
	}
	return err
}

func (c *Client) ListDatasets(ctx context.Context) ([]domain.DifyDataset, error) {
	var out []domain.DifyDataset
	for page := 1; page <= 20; page++ {
		var r struct {
			Data []struct {
				ID            string `json:"id"`
				Name          string `json:"name"`
				DocumentCount int    `json:"document_count"`
			} `json:"data"`
			HasMore bool `json:"has_more"`
		}
		if err := c.call(ctx, http.MethodGet, fmt.Sprintf("/datasets?page=%d&limit=100", page), nil, &r); err != nil {
			return nil, err
		}
		for _, d := range r.Data {
			out = append(out, domain.DifyDataset{ID: d.ID, Name: d.Name, Documents: d.DocumentCount})
		}
		if !r.HasMore {
			break
		}
	}
	return out, nil
}

func IsFDA(ch *domain.ChunkOptions) bool { return ch != nil && ch.Mode == "fda" }

// prepare turns Markdown into the text Dify receives: in FDA mode the chunks are built here and
// joined with fdachunk.Separator, which the process rule then splits on.
func prepare(name, text string, ch *domain.ChunkOptions) string {
	if !IsFDA(ch) {
		return text
	}
	return fdachunk.Build(text, name, ch.Split).Text
}

func processRule(ch *domain.ChunkOptions) map[string]any {
	if IsFDA(ch) {
		return map[string]any{
			"mode": "custom",
			"rules": map[string]any{
				"pre_processing_rules": []map[string]any{
					{"id": "remove_extra_spaces", "enabled": false},
					{"id": "remove_urls_emails", "enabled": false},
				},
				"segmentation": map[string]any{"separator": fdachunk.Separator, "max_tokens": fdachunk.MaxTokens, "chunk_overlap": 0},
			},
		}
	}
	if ch == nil || ch.Mode != "custom" {
		return map[string]any{"mode": "automatic"}
	}
	sep := ch.Separator
	if sep == "" {
		sep = `\n\n`
	}
	maxTok, overlap := ch.MaxTokens, ch.Overlap
	if maxTok == 0 {
		maxTok = 800
	}
	if overlap == 0 {
		overlap = 80
	}
	return map[string]any{
		"mode": "custom",
		"rules": map[string]any{
			"pre_processing_rules": []map[string]any{
				{"id": "remove_extra_spaces", "enabled": true},
				{"id": "remove_urls_emails", "enabled": false},
			},
			"segmentation": map[string]any{
				"separator": strings.ReplaceAll(sep, `\n`, "\n"), "max_tokens": maxTok, "chunk_overlap": overlap,
			},
		},
	}
}

type docResp struct {
	Document struct {
		ID string `json:"id"`
	} `json:"document"`
}

func (c *Client) CreateByText(ctx context.Context, datasetID, name, text, indexing string, ch *domain.ChunkOptions) (string, error) {
	if indexing == "" {
		indexing = "high_quality"
	}
	var r docResp
	body := map[string]any{"name": name, "text": prepare(name, text, ch), "indexing_technique": indexing, "process_rule": processRule(ch)}
	if IsFDA(ch) {
		body["doc_form"] = "text_model"
		body["doc_language"] = "Thai"
	}
	err := c.callEither(ctx, http.MethodPost, "/datasets/"+datasetID+"/document/create-by-text",
		"/datasets/"+datasetID+"/document/create_by_text", body, &r)
	return r.Document.ID, err
}

func (c *Client) UpdateByText(ctx context.Context, datasetID, documentID, name, text string, ch *domain.ChunkOptions) (string, error) {
	var r docResp
	body := map[string]any{"name": name, "text": prepare(name, text, ch), "process_rule": processRule(ch)}
	p := "/datasets/" + datasetID + "/documents/" + documentID
	err := c.callEither(ctx, http.MethodPost, p+"/update-by-text", p+"/update_by_text", body, &r)
	if r.Document.ID == "" {
		r.Document.ID = documentID
	}
	return r.Document.ID, err
}

type docRow struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Enabled        bool   `json:"enabled"`
	Archived       bool   `json:"archived"`
	IndexingStatus string `json:"indexing_status"`
	DisplayStatus  string `json:"display_status"`
	Error          string `json:"error"`
	WordCount      int    `json:"word_count"`
	SegmentCount   int    `json:"segment_count"`
	HitCount       int    `json:"hit_count"`
	CreatedAt      int64  `json:"created_at"`
}

func (d docRow) toDomain() domain.DifyDocument {
	return domain.DifyDocument{ID: d.ID, Name: d.Name, Enabled: d.Enabled && !d.Archived, Status: d.IndexingStatus,
		Error: d.Error, Words: d.WordCount, Segments: d.SegmentCount, Hits: d.HitCount, CreatedAt: d.CreatedAt}
}

func (c *Client) ListDocuments(ctx context.Context, datasetID string) ([]domain.DifyDocument, error) {
	var out []domain.DifyDocument
	for page := 1; page <= 100; page++ {
		var r struct {
			Data    []docRow `json:"data"`
			HasMore bool     `json:"has_more"`
		}
		if err := c.call(ctx, http.MethodGet, fmt.Sprintf("/datasets/%s/documents?page=%d&limit=100", datasetID, page), nil, &r); err != nil {
			return nil, err
		}
		for _, d := range r.Data {
			out = append(out, d.toDomain())
		}
		if !r.HasMore {
			break
		}
	}
	return out, nil
}

// SetDocumentsEnabled enables or disables documents (there is deliberately no delete).
func (c *Client) SetDocumentsEnabled(ctx context.Context, datasetID string, ids []string, enabled bool) error {
	action := "disable"
	if enabled {
		action = "enable"
	}
	return c.call(ctx, http.MethodPatch, "/datasets/"+datasetID+"/documents/status/"+action, map[string]any{"document_ids": ids}, nil)
}

// DocumentStatus returns one document's indexing status ("completed", "error", ...) and error text.
func (c *Client) DocumentStatus(ctx context.Context, datasetID, documentID string) (string, string, error) {
	var d docRow
	err := c.call(ctx, http.MethodGet, "/datasets/"+datasetID+"/documents/"+documentID, nil, &d)
	if he, ok := err.(*httpErr); ok && (he.status == 404 || he.status == 405) {
		docs, e := c.ListDocuments(ctx, datasetID)
		if e != nil {
			return "", "", e
		}
		for _, x := range docs {
			if x.ID == documentID {
				return x.Status, x.Error, nil
			}
		}
		return "", "", fmt.Errorf("ไม่พบเอกสารใน Dify")
	}
	return d.IndexingStatus, d.Error, err
}

func (c *Client) Retrieve(ctx context.Context, datasetID, query string) ([]domain.DifyRecord, error) {
	var r struct {
		Records []struct {
			Score   float64 `json:"score"`
			Segment struct {
				Content  string `json:"content"`
				Document struct {
					Name string `json:"name"`
				} `json:"document"`
			} `json:"segment"`
		} `json:"records"`
	}
	if err := c.call(ctx, http.MethodPost, "/datasets/"+datasetID+"/retrieve", map[string]any{"query": query}, &r); err != nil {
		return nil, err
	}
	out := make([]domain.DifyRecord, 0, len(r.Records))
	for _, x := range r.Records {
		out = append(out, domain.DifyRecord{Score: x.Score, Document: x.Segment.Document.Name, Content: x.Segment.Content})
	}
	return out, nil
}
