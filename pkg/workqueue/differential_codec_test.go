package workqueue

import (
	"encoding/json"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Differential codec (D3): canonical encoding, typed canonical numbers, identity
// and decimal validation, and closed reason enums over the shared fixtures.

func TestDifferentialCodec(t *testing.T) {
	t.Run("canonical", func(t *testing.T) {
		var canonical struct {
			Valid []struct {
				Input string `json:"input"`
			} `json:"valid"`
			Invalid []string `json:"invalid"`
		}
		loadFixture(t, "canonical.json", &canonical)
		texts := []string{}
		for _, fixture := range canonical.Valid {
			texts = append(texts, fixture.Input)
		}
		texts = append(texts, canonical.Invalid...)
		data, err := os.ReadFile("../../actions/setup/js/work_queue_conformance_fixtures.json")
		require.NoError(t, err)
		var codec struct {
			Codec []struct {
				Input string `json:"input"`
			} `json:"codec"`
		}
		require.NoError(t, json.Unmarshal(data, &codec))
		for _, fixture := range codec.Codec {
			texts = append(texts, fixture.Input)
		}
		inputs := make([]map[string]string, len(texts))
		actual := make([]string, len(texts))
		for index, text := range texts {
			inputs[index] = map[string]string{"text": text}
			value, err := Canonical([]byte(text))
			actual[index] = oracleResult(t, string(value), err)
		}
		requireOracle(t, texts, oracleBatch(t, "canonical", "fixtures", inputs), actual)
	})

	t.Run("canonicalTyped", func(t *testing.T) {
		var typed struct {
			Cases []struct {
				Name      string `json:"name"`
				Literal   string `json:"literal"`
				Container string `json:"container"`
			} `json:"cases"`
		}
		loadFixture(t, "canonical-typed.json", &typed)
		inputs := make([]map[string]string, len(typed.Cases))
		labels := make([]string, len(typed.Cases))
		actual := make([]string, len(typed.Cases))
		for index, fixture := range typed.Cases {
			inputs[index] = map[string]string{"literal": fixture.Literal, "container": fixture.Container}
			labels[index] = fixture.Name
			number, err := strconv.ParseFloat(strings.TrimPrefix(fixture.Literal, "+"), 64)
			if fixture.Literal == "-Infinity" {
				number, err = math.Inf(-1), nil
			}
			require.NoError(t, err, fixture.Name)
			value := map[string]any{
				"root":   number,
				"object": map[string]any{"value": number},
				"array":  []any{number},
				"nested": map[string]any{"payload": map[string]any{"numbers": []any{number}, "sentinel": "9007199254740993"}},
			}[fixture.Container]
			encoded, err := CanonicalValue(value)
			actual[index] = oracleResult(t, string(encoded), err)
		}
		requireOracle(t, labels, oracleBatch(t, "canonicalTyped", "fixtures", inputs), actual)
	})

	t.Run("identity", func(t *testing.T) {
		var identities struct {
			Identity []struct {
				Text   string `json:"text"`
				Repeat int    `json:"repeat"`
			} `json:"identity"`
			Decimal []struct {
				Digits int `json:"digits"`
			} `json:"decimal"`
		}
		loadFixture(t, "identity-validation.json", &identities)
		values := []any{nil, json.Number("1"), "", "a\x00", "a\x7f", "ok"}
		for _, fixture := range identities.Identity {
			values = append(values, strings.Repeat(fixture.Text, fixture.Repeat))
		}
		inputs := make([]map[string]any, len(values))
		actual := make([]string, len(values))
		for index, value := range values {
			inputs[index] = map[string]any{"value": value}
			result, err := identity(value, "identity")
			actual[index] = oracleResult(t, result, err)
		}
		requireOracle(t, nil, oracleBatch(t, "identity", "fixtures", inputs), actual)

		decimals := []any{nil, json.Number("1"), "", "0", "01", "-1", "1.5", "12"}
		for _, fixture := range identities.Decimal {
			decimals = append(decimals, strings.Repeat("9", fixture.Digits))
		}
		inputs = make([]map[string]any, len(decimals))
		actual = make([]string, len(decimals))
		for index, value := range decimals {
			inputs[index] = map[string]any{"value": value}
			result, err := decimal(value, "native ID", "ledger_invalid")
			actual[index] = oracleResult(t, result, err)
		}
		requireOracle(t, nil, oracleBatch(t, "decimal", "fixtures", inputs), actual)
	})

	t.Run("reasons", func(t *testing.T) {
		var reasons struct {
			Cases []struct {
				Name   string `json:"name"`
				Kind   string `json:"kind"`
				Reason any    `json:"reason"`
			} `json:"cases"`
		}
		loadFixture(t, "reason-validation.json", &reasons)
		inputs := make([]map[string]any, len(reasons.Cases))
		labels := make([]string, len(reasons.Cases))
		actual := make([]string, len(reasons.Cases))
		for index, fixture := range reasons.Cases {
			operation := map[string]any{"kind": fixture.Kind, "reason": fixture.Reason}
			switch fixture.Kind {
			case "ClaimCancellation":
				operation["work_id"], operation["claim_id"] = "w", "c"
			case "WorkCancellation":
				operation["work_id"] = "w"
			default:
				operation["dispatch_id"] = "d"
			}
			inputs[index] = map[string]any{"operation": operation}
			labels[index] = fixture.Name
			data, err := json.Marshal(operation)
			require.NoError(t, err)
			value, err := decodeStrict(data)
			require.NoError(t, err)
			_, err = validateOperationValue(value)
			actual[index] = oracleResult(t, true, err)
		}
		requireOracle(t, labels, oracleBatch(t, "validateOperation", "reasons", inputs), actual)
	})
}
