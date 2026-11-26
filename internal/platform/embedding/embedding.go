// Package embedding defines the text embedding provider used by knowledge
// indexing and retrieval. The hash provider is a deterministic local fallback
// for development and tests; production deployments plug a model-backed
// provider through the same interface.
package embedding

import (
	"context"
	"errors"
	"hash/fnv"
	"math"
	"strings"
	"unicode"
)

// Provider turns text into a dense vector.
type Provider interface {
	Embed(ctx context.Context, text string) ([]float32, error)
	Dimension() int
	ModelCode() string
}

// HashProvider builds deterministic bag-of-tokens vectors. It is not semantic
// but keeps indexing and retrieval paths exercised without external services.
type HashProvider struct {
	dimension int
	modelCode string
}

// NewHashProvider builds the deterministic provider.
func NewHashProvider(dimension int, modelCode string) (*HashProvider, error) {
	if dimension <= 0 || dimension > 4096 {
		return nil, errors.New("embedding dimension must be between 1 and 4096")
	}
	code := strings.TrimSpace(modelCode)
	if code == "" {
		code = "local-hash"
	}
	return &HashProvider{dimension: dimension, modelCode: code}, nil
}

// Dimension returns the vector size.
func (p *HashProvider) Dimension() int { return p.dimension }

// ModelCode identifies the producing model for stored metadata.
func (p *HashProvider) ModelCode() string { return p.modelCode }

// Embed hashes normalized tokens into the vector and L2-normalizes it.
func (p *HashProvider) Embed(_ context.Context, text string) ([]float32, error) {
	vector := make([]float32, p.dimension)
	for _, token := range tokenize(text) {
		hasher := fnv.New32a()
		_, _ = hasher.Write([]byte(token))
		index := int(hasher.Sum32() % uint32(p.dimension))
		vector[index] += 1
	}
	var norm float64
	for _, value := range vector {
		norm += float64(value) * float64(value)
	}
	if norm == 0 {
		return vector, nil
	}
	norm = math.Sqrt(norm)
	for index := range vector {
		vector[index] = float32(float64(vector[index]) / norm)
	}
	return vector, nil
}

// tokenize splits text into lower-case letter/digit tokens, with CJK runs also
// contributing bigrams so unsegmented Chinese text still matches.
func tokenize(text string) []string {
	lowered := strings.ToLower(text)
	tokens := make([]string, 0, len(lowered)/2)
	builder := strings.Builder{}
	flush := func() {
		if builder.Len() > 0 {
			tokens = append(tokens, builder.String())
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
					tokens = append(tokens, string([]rune{r, runes[index+1]}))
				}
			}
			continue
		}
		flush()
	}
	flush()
	return tokens
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// Cosine returns the similarity of two equal-length vectors.
func Cosine(left, right []float32) float64 {
	if len(left) != len(right) || len(left) == 0 {
		return 0
	}
	var dot, leftNorm, rightNorm float64
	for index := range left {
		dot += float64(left[index]) * float64(right[index])
		leftNorm += float64(left[index]) * float64(left[index])
		rightNorm += float64(right[index]) * float64(right[index])
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0
	}
	return dot / (math.Sqrt(leftNorm) * math.Sqrt(rightNorm))
}
