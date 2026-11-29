package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/types"
	"example.com/aihr/hrms/internal/platform/vectorstore"
)

// viewer carries the ACL principals of the current member.
type viewer struct {
	membershipID uint64
	roleIDs      []uint64
	departmentID uint64
}

func (s *Service) currentViewer(ctx context.Context) (viewer, error) {
	membershipID, roleIDs, err := s.identity.AccessPrinciples(ctx)
	if err != nil {
		return viewer{}, apperr.From(err)
	}
	result := viewer{membershipID: membershipID, roleIDs: roleIDs}
	if s.employment != nil {
		if departmentID, ok := s.employment.SelfDepartmentID(ctx); ok {
			result.departmentID = departmentID
		}
	}
	return result, nil
}

// canRead applies the document visibility and ACL rules for one viewer.
func canRead(document Document, grants []DocumentACL, v viewer) bool {
	if document.Visibility == VisibilityTenant {
		return true
	}
	if document.Visibility != VisibilityRestricted {
		return false
	}
	for _, grant := range grants {
		if grant.PermissionCode != PermissionRead {
			continue
		}
		switch grant.PrincipalType {
		case PrincipalMembership:
			if grant.PrincipalID == v.membershipID {
				return true
			}
		case PrincipalRole:
			for _, roleID := range v.roleIDs {
				if grant.PrincipalID == roleID {
					return true
				}
			}
		case PrincipalDepartment:
			if v.departmentID != 0 && grant.PrincipalID == v.departmentID {
				return true
			}
		}
	}
	return false
}

// effectiveOn reports whether the document is effective on a date.
func effectiveOn(document Document, on time.Time) bool {
	day := time.Date(on.Year(), on.Month(), on.Day(), 0, 0, 0, 0, time.UTC)
	if document.EffectiveFrom != nil && document.EffectiveFrom.After(day) {
		return false
	}
	if document.EffectiveTo != nil && document.EffectiveTo.Before(day) {
		return false
	}
	return true
}

// SearchInput is the knowledge search request.
type SearchInput struct {
	Query            string
	KnowledgeBaseIDs []uint64
	TopK             int
}

// SearchResult is one authorized evidence chunk.
type SearchResult struct {
	CitationID      string  `json:"citationId"`
	DocumentID      string  `json:"documentId"`
	DocumentTitle   string  `json:"documentTitle"`
	DocumentVersion uint32  `json:"documentVersion"`
	ChunkIndex      uint32  `json:"chunkIndex"`
	Page            *uint16 `json:"page,omitempty"`
	Snippet         string  `json:"snippet"`
	Score           float64 `json:"score"`
}

// SearchResponse wraps the ranked results.
type SearchResponse struct {
	Query   string         `json:"query"`
	Results []SearchResult `json:"results"`
	HasMore bool           `json:"hasMore"`
}

// normalizeTerms extracts searchable terms; CJK text also yields bigrams so a
// query without spaces still matches Chinese document content.
func normalizeTerms(query string) []string {
	lowered := strings.ToLower(query)
	terms := []string{}
	builder := strings.Builder{}
	flush := func() {
		if builder.Len() > 0 {
			terms = append(terms, builder.String())
			builder.Reset()
		}
	}
	runes := []rune(lowered)
	for index, r := range runes {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
			if isCJK(r) {
				flush()
				if index+1 < len(runes) && isCJK(runes[index+1]) {
					terms = append(terms, string([]rune{r, runes[index+1]}))
				}
			}
			continue
		}
		flush()
	}
	flush()
	return terms
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// scoreChunk counts term occurrences, weighted by term length.
func scoreChunk(content string, terms []string) float64 {
	if len(terms) == 0 {
		return 0
	}
	lowered := strings.ToLower(content)
	score := 0.0
	for _, term := range terms {
		if term == "" {
			continue
		}
		count := strings.Count(lowered, term)
		if count > 0 {
			score += float64(count) * float64(len([]rune(term)))
		}
	}
	return score
}

// snippet extracts a short excerpt around the first matching term.
func snippet(content string, terms []string, limit int) string {
	lowered := strings.ToLower(content)
	index := -1
	for _, term := range terms {
		if term == "" {
			continue
		}
		found := strings.Index(lowered, term)
		if found >= 0 && (index < 0 || found < index) {
			index = found
		}
	}
	runes := []rune(content)
	if limit <= 0 || len(runes) <= limit {
		return strings.TrimSpace(content)
	}
	start := 0
	if index > 0 {
		prefixRunes := len([]rune(lowered[:index]))
		start = prefixRunes - limit/3
		if start < 0 {
			start = 0
		}
	}
	end := start + limit
	if end > len(runes) {
		end = len(runes)
		start = end - limit
		if start < 0 {
			start = 0
		}
	}
	excerpt := strings.TrimSpace(string(runes[start:end]))
	if start > 0 {
		excerpt = "…" + excerpt
	}
	if end < len(runes) {
		excerpt += "…"
	}
	return excerpt
}

// Search blends lexical and vector recall over the same authorized documents.
// SQL is authoritative; the vector index only supplies candidate chunk IDs.
func (s *Service) Search(ctx context.Context, input SearchInput) (SearchResponse, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return SearchResponse{}, err
	}
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return SearchResponse{}, apperr.Validation(apperr.FieldError{Field: "query", Code: "REQUIRED", Message: "搜索内容不能为空。"})
	}
	if len([]rune(query)) > 500 {
		return SearchResponse{}, apperr.Validation(apperr.FieldError{Field: "query", Code: "TOO_LONG", Message: "搜索内容不能超过 500 个字符。"})
	}
	topK := input.TopK
	if topK <= 0 {
		topK = 5
	}
	if topK > 20 {
		topK = 20
	}
	terms := normalizeTerms(query)
	response := SearchResponse{Query: query, Results: []SearchResult{}}
	if len(terms) == 0 {
		return response, nil
	}
	documents, err := s.authorizedSearchDocuments(ctx, actor.TenantID, input.KnowledgeBaseIDs, nil)
	if err != nil {
		return SearchResponse{}, err
	}
	if len(documents) == 0 {
		return response, nil
	}
	accessibleIDs := searchDocumentIDs(documents)
	vectorScores := map[uint64]float64{}
	if s.embedding != nil && s.vectors != nil {
		vectorScores = s.vectorCandidates(ctx, actor.TenantID, query, topK, documents)
		if err := ctx.Err(); err != nil {
			return SearchResponse{}, err
		}
		// Recall is a network call. Membership, ACL, version and status may have
		// changed while it was in flight, even if it returned no usable hits.
		latest, err := s.authorizedSearchDocuments(ctx, actor.TenantID, input.KnowledgeBaseIDs, accessibleIDs)
		if err != nil {
			return SearchResponse{}, err
		}
		for id, doc := range latest {
			if documents[id].VersionNo != doc.VersionNo {
				delete(latest, id)
			}
		}
		documents = latest
		accessibleIDs = searchDocumentIDs(documents)
	}
	chunks, err := s.store.ChunksByDocuments(ctx, actor.TenantID, accessibleIDs, 4000)
	if err != nil {
		return SearchResponse{}, apperr.From(err)
	}
	vectorIDs := make([]uint64, 0, len(vectorScores))
	for id := range vectorScores {
		vectorIDs = append(vectorIDs, id)
	}
	// Rehydrate vector IDs independently of the lexical scan limit.
	vectorChunks, err := s.store.activeChunksByIDs(ctx, actor.TenantID, accessibleIDs, vectorIDs)
	if err != nil {
		return SearchResponse{}, apperr.From(err)
	}
	byID := make(map[uint64]Chunk, len(chunks)+len(vectorChunks))
	for _, chunk := range chunks {
		byID[chunk.ID] = chunk
	}
	verifiedScores := make(map[uint64]float64, len(vectorChunks))
	for _, chunk := range vectorChunks {
		if chunk.EmbeddingModelCode == s.embedding.ModelCode() {
			verifiedScores[chunk.ID] = vectorScores[chunk.ID]
			byID[chunk.ID] = chunk
		}
	}
	type scored struct {
		chunk Chunk
		text  string
		score float64
	}
	ranked := make([]scored, 0, len(byID))
	for _, chunk := range byID {
		text, decryptErr := s.cipher.DecryptString(chunk.ChunkTextCiphertext)
		if decryptErr != nil {
			continue
		}
		score := scoreChunk(text, terms)
		if len(verifiedScores) > 0 {
			// Bound lexical and cosine to comparable ranges. Either lane can
			// contribute a result; overlapping chunks receive both signals.
			score = score/(1+score) + verifiedScores[chunk.ID]
		}
		if score > 0 {
			ranked = append(ranked, scored{chunk: chunk, text: text, score: score})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score == ranked[j].score {
			if ranked[i].chunk.DocumentID == ranked[j].chunk.DocumentID {
				return ranked[i].chunk.ChunkIndex < ranked[j].chunk.ChunkIndex
			}
			return ranked[i].chunk.DocumentID < ranked[j].chunk.DocumentID
		}
		return ranked[i].score > ranked[j].score
	})
	limit := topK
	hasMore := false
	if len(ranked) > limit {
		hasMore = true
		ranked = ranked[:limit]
	}
	results := make([]SearchResult, 0, len(ranked))
	for _, item := range ranked {
		document := documents[item.chunk.DocumentID]
		results = append(results, SearchResult{
			CitationID:      ids.Encode(ids.Citation, item.chunk.ID),
			DocumentID:      ids.Encode(ids.Document, document.ID),
			DocumentTitle:   document.DocumentTitle,
			DocumentVersion: document.VersionNo,
			ChunkIndex:      item.chunk.ChunkIndex,
			Page:            item.chunk.SourcePage,
			Snippet:         snippet(item.text, terms, 240),
			Score:           item.score,
		})
	}
	return SearchResponse{Query: query, Results: results, HasMore: hasMore}, nil
}

func (s *Service) authorizedSearchDocuments(ctx context.Context, tenantID uint64, baseIDs, documentIDs []uint64) (map[uint64]Document, error) {
	current, err := s.currentViewer(ctx)
	if err != nil {
		return nil, err
	}
	documents, err := s.store.indexedDocuments(ctx, tenantID, baseIDs, documentIDs, 500)
	if err != nil {
		return nil, apperr.From(err)
	}
	ids := make([]uint64, 0, len(documents))
	for _, document := range documents {
		ids = append(ids, document.ID)
	}
	grants, err := s.store.ACLForDocuments(ctx, tenantID, ids)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make(map[uint64]Document, len(documents))
	now := s.now().UTC()
	for _, document := range documents {
		if effectiveOn(document, now) && canRead(document, grants[document.ID], current) {
			result[document.ID] = document
		}
	}
	return result, nil
}

func searchDocumentIDs(documents map[uint64]Document) []uint64 {
	ids := make([]uint64, 0, len(documents))
	for id := range documents {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func documentVersionKey(doc Document) string {
	return strconv.FormatUint(doc.ID, 10) + ":" + strconv.FormatUint(uint64(doc.VersionNo), 10)
}

func (s *Service) vectorCandidates(ctx context.Context, tenantID uint64, query string, topK int, documents map[uint64]Document) map[uint64]float64 {
	vector, err := s.embedding.Embed(ctx, query)
	if err != nil || len(vector) == 0 {
		return nil
	}
	scope := vectorstore.SearchScope{TenantID: tenantID, EmbeddingModel: s.embedding.ModelCode()}
	for _, id := range searchDocumentIDs(documents) {
		scope.DocumentVersions = append(scope.DocumentVersions, documentVersionKey(documents[id]))
	}
	limit := topK * 4
	hits, err := s.vectors.Search(ctx, s.vectorCollection, vector, limit, scope)
	if err != nil {
		return nil
	}
	scores := make(map[uint64]float64, min(limit, len(hits)))
	for _, hit := range hits[:min(limit, len(hits))] {
		id, err := strconv.ParseUint(hit.ID, 10, 64)
		if err != nil || id == 0 || hit.Score <= 0 || math.IsNaN(hit.Score) || math.IsInf(hit.Score, 0) {
			continue
		}
		scores[id] = max(scores[id], min(1, hit.Score))
	}
	return scores
}

// Citation is the authorized full excerpt behind a citation identifier.
type Citation struct {
	CitationID      string  `json:"citationId"`
	DocumentID      string  `json:"documentId"`
	DocumentTitle   string  `json:"documentTitle"`
	DocumentVersion uint32  `json:"documentVersion"`
	ChunkIndex      uint32  `json:"chunkIndex"`
	Page            *uint16 `json:"page,omitempty"`
	Content         string  `json:"content"`
	ContentSHA256   string  `json:"contentSha256"`
}

// GetCitation re-authorizes the document before returning the excerpt.
func (s *Service) GetCitation(ctx context.Context, citationID uint64) (Citation, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return Citation{}, err
	}
	chunk, err := s.store.ChunkByID(ctx, actor.TenantID, citationID)
	if err != nil {
		return Citation{}, apperr.From(err)
	}
	document, err := s.store.DocumentByID(ctx, actor.TenantID, chunk.DocumentID)
	if err != nil {
		return Citation{}, apperr.From(err)
	}
	if chunk.Status != "active" || document.ArchivedAt != nil || document.ProcessingStatus != DocumentIndexed || !effectiveOn(document, s.now().UTC()) {
		return Citation{}, apperr.NotFound
	}
	current, err := s.currentViewer(ctx)
	if err != nil {
		return Citation{}, err
	}
	grants, err := s.store.ACL(ctx, actor.TenantID, document.ID)
	if err != nil {
		return Citation{}, apperr.From(err)
	}
	if !canRead(document, grants, current) {
		return Citation{}, apperr.NotFound
	}
	content, err := s.cipher.DecryptString(chunk.ChunkTextCiphertext)
	if err != nil {
		return Citation{}, apperr.Internal
	}
	return Citation{
		CitationID:      ids.Encode(ids.Citation, chunk.ID),
		DocumentID:      ids.Encode(ids.Document, document.ID),
		DocumentTitle:   document.DocumentTitle,
		DocumentVersion: document.VersionNo,
		ChunkIndex:      chunk.ChunkIndex,
		Page:            chunk.SourcePage,
		Content:         content,
		ContentSHA256:   fmt.Sprintf("%x", document.ContentSHA256),
	}, nil
}

// storedVector reads a chunk embedding persisted at finalize time.
func storedVector(metadata types.JSON) []float32 {
	if len(metadata) == 0 {
		return nil
	}
	var payload struct {
		Vector []float32 `json:"vector"`
	}
	if err := json.Unmarshal(metadata, &payload); err != nil || len(payload.Vector) == 0 {
		return nil
	}
	return payload.Vector
}
