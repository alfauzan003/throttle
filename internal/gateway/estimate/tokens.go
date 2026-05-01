package estimate

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"sync"

	tiktoken "github.com/pkoukk/tiktoken-go"

	"github.com/habibalfauzan1/throttle/internal/gateway/providers"
)

const fallbackEncoding = "cl100k_base"

//go:embed encodings/cl100k_base.tiktoken
var cl100kBaseBPE []byte

var loaderOnce sync.Once

type Estimate struct {
	InputTokens  int
	OutputTokens int
	CostUSD      float64
}

func CountMessages(model string, messages []providers.Message) (int, error) {
	encoding, err := encodingForModel(model)
	if err != nil {
		return 0, err
	}

	total := 0
	for _, message := range messages {
		total += 4
		total += len(encoding.Encode(message.Role, nil, nil))
		total += len(encoding.Encode(message.Content, nil, nil))
	}
	total += 2
	return total, nil
}

func Cost(table providers.PricingTable, model string, messages []providers.Message, maxTokens int) (Estimate, error) {
	pricing, ok := table.Lookup(model)
	if !ok {
		return Estimate{}, fmt.Errorf("missing pricing for model %q", model)
	}

	inputTokens, err := CountMessages(model, messages)
	if err != nil {
		return Estimate{}, err
	}
	if maxTokens < 0 {
		maxTokens = 0
	}

	cost := (float64(inputTokens)*pricing.InputPerMillion + float64(maxTokens)*pricing.OutputPerMillion) / 1_000_000
	return Estimate{
		InputTokens:  inputTokens,
		OutputTokens: maxTokens,
		CostUSD:      cost,
	}, nil
}

func encodingForModel(model string) (*tiktoken.Tiktoken, error) {
	loaderOnce.Do(func() {
		tiktoken.SetBpeLoader(embeddedBpeLoader{
			fallback: tiktoken.NewDefaultBpeLoader(),
		})
	})

	candidates := []string{model}
	if parts := strings.SplitN(model, "/", 2); len(parts) == 2 {
		candidates = append(candidates, parts[1])
	}
	candidates = append(candidates, "gpt-4")

	for _, candidate := range candidates {
		enc, err := tiktoken.EncodingForModel(candidate)
		if err == nil {
			return enc, nil
		}
	}

	enc, err := tiktoken.GetEncoding(fallbackEncoding)
	if err != nil {
		return nil, fmt.Errorf("get fallback encoding: %w", err)
	}
	return enc, nil
}

type embeddedBpeLoader struct {
	fallback tiktoken.BpeLoader
}

func (l embeddedBpeLoader) LoadTiktokenBpe(source string) (map[string]int, error) {
	if strings.HasSuffix(source, "cl100k_base.tiktoken") {
		return parseEmbeddedBPE(cl100kBaseBPE)
	}
	return l.fallback.LoadTiktokenBpe(source)
}

func parseEmbeddedBPE(raw []byte) (map[string]int, error) {
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	ranks := make(map[string]int, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, " ")
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid bpe line %q", line)
		}

		token, err := base64.StdEncoding.DecodeString(parts[0])
		if err != nil {
			return nil, fmt.Errorf("decode token: %w", err)
		}
		rank, err := strconv.Atoi(parts[1])
		if err != nil {
			return nil, fmt.Errorf("decode rank: %w", err)
		}
		ranks[string(token)] = rank
	}
	return ranks, nil
}
