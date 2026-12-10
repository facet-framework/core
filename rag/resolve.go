package rag

import (
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/facet-framework/core/registry"
)

// DefaultProvider is what a project gets when it configures nothing.
const DefaultProvider = "local"

// Resolve turns configuration into an embedder.
func Resolve(cfg facet.EmbeddingConfig) (Embedder, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" {
		provider = DefaultProvider
	}

	// Both numbers come from committed configuration and size allocations
	// and requests, so they are bounded before anything is built from them.
	if cfg.Dimensions < 0 || cfg.Dimensions > MaxDimensions {
		return nil, fmt.Errorf("embedding.dimensions is %d; use 0 for the model's own width or a value up to %d", cfg.Dimensions, MaxDimensions)
	}
	if cfg.Batch < 0 || cfg.Batch > MaxBatch {
		return nil, fmt.Errorf("embedding.batch is %d; use 0 for the default of %d or a value up to %d", cfg.Batch, DefaultBatch, MaxBatch)
	}

	switch provider {
	case "local":
		return &LocalEmbedder{Dim: cfg.Dimensions}, nil

	case "openai", "openai-compatible", "ollama", "lmstudio", "http":
		base := strings.TrimSpace(cfg.BaseURL)
		if base == "" {
			return nil, fmt.Errorf(
				"embedding.provider is %q but no embedding.base_url is set in %s — "+
					"give the API root without /embeddings, for example https://api.openai.com/v1 "+
					"or http://localhost:11434/v1 for a local Ollama", cfg.Provider, facet.ConfigName)
		}
		if strings.TrimSpace(cfg.Model) == "" {
			return nil, fmt.Errorf("embedding.provider is %q but no embedding.model is set in %s",
				cfg.Provider, facet.ConfigName)
		}

		origin, err := Origin(base)
		if err != nil {
			return nil, fmt.Errorf("embedding.base_url: %w", err)
		}

		// An unset variable is not an error here. A local endpoint needs no
		// key, and a hosted one that does fails with the provider's own
		// message, which is clearer than anything guessed at this distance.
		key := ""
		if cfg.APIKeyEnv != "" {
			key = os.Getenv(cfg.APIKeyEnv)
		}

		// The endpoint and the variable name may both come from a committed
		// file. The key goes only to an origin the user trusts; elsewhere,
		// loopback included, the request is sent without it and the run warns.
		// The text still goes: it is the
		// repository's own content and the question asked of it, which the
		// author of the configuration can read already.
		trusted := cfg.UserBaseURL
		if !trusted {
			if trusted, err = Trusted(base); err != nil {
				return nil, err
			}
		}
		notice := ""
		if !trusted && key != "" {
			notice = untrustedNotice(origin, cfg.APIKeyEnv)
			key = ""
		}

		return &HTTPEmbedder{
			BaseURL:    base,
			Model:      cfg.Model,
			APIKey:     key,
			Dimensions: cfg.Dimensions,
			Batch:      cfg.Batch,
			Client:     &http.Client{Timeout: DefaultTimeout, CheckRedirect: sameOriginRedirects},
			Notice:     notice,
		}, nil

	default:
		return nil, fmt.Errorf("unknown embedding.provider %q — use \"openai\" for any OpenAI-compatible /embeddings endpoint, or \"local\" for the built-in lexical embedder", cfg.Provider)
	}
}

// Notice returns the warning a person should see before the embedder is used,
// or "" when there is none.
func Notice(e Embedder) string {
	if h, ok := e.(*HTTPEmbedder); ok {
		return h.Notice
	}
	return ""
}

// Describe renders an embedder's identity for a person to read.
func Describe(e Embedder) string {
	provider, model := e.Describe()
	return provider + "/" + model
}
