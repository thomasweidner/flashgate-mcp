package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"slices"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/execution"
)

// Fingerprint identifies effective content. It carries no caller or policy
// binding and is never used to look up or authorize a view.
type Fingerprint [sha256.Size]byte

func (f Fingerprint) String() string { return "sha256:" + hex.EncodeToString(f[:]) }

func (v *CatalogView) Fingerprint() Fingerprint { return v.fingerprint }

func (v *CatalogView) InstructionFingerprint() Fingerprint { return v.instructionFingerprint }

func (v *CatalogView) identify() error {
	type tool struct {
		Definition json.RawMessage
		Variants   []execution.OperationKey
	}
	tools := make([]tool, 0, len(v.order))
	for _, name := range v.order {
		entry := v.entries[name]
		metadata := entry.tool.(catalogMetadata)
		variants := slices.Clone(entry.variants)
		slices.SortFunc(variants, func(a, b execution.OperationKey) int {
			if order := strings.Compare(string(a.Name), string(b.Name)); order != 0 {
				return order
			}
			return strings.Compare(string(a.Variant), string(b.Variant))
		})
		tools = append(tools, tool{json.RawMessage(metadata.canonical), variants})
	}
	var err error
	v.fingerprint, err = viewFingerprint("flashgate/catalog-view/v1", v.composition.Protocol(), tools)
	if err != nil {
		return err
	}
	v.instructionFingerprint, err = viewFingerprint("flashgate/instruction-view/v1", v.composition.Protocol(), v.instructions)
	return err
}

func viewFingerprint(contract string, revision execution.Protocol, content any) (Fingerprint, error) {
	encoded, err := json.Marshal([3]any{contract, revision, content})
	if err != nil {
		return Fingerprint{}, err
	}
	return sha256.Sum256(encoded), nil
}

func canonicalDefinition(definition string) (json.RawMessage, error) {
	decoder := json.NewDecoder(strings.NewReader(definition))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil {
		return nil, err
	}
	// Marshal orders map keys and gives all strings the same escaping. Arrays
	// preserve order. Numbers remain exact, including schema bounds above 2^53.
	return json.Marshal(normalizeNumbers(object))
}

func normalizeNumbers(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, element := range typed {
			typed[key] = normalizeNumbers(element)
		}
	case []any:
		for index, element := range typed {
			typed[index] = normalizeNumbers(element)
		}
	case json.Number:
		return normalizeNumber(typed)
	}
	return value
}

func normalizeNumber(value json.Number) json.Number {
	number, negative := strings.CutPrefix(string(value), "-")
	mantissa := number
	var exponent big.Int
	if index := strings.IndexAny(number, "eE"); index >= 0 {
		mantissa = number[:index]
		exponent.SetString(number[index+1:], 10) // The JSON decoder validates the exponent.
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return "0"
	}
	significand := strings.TrimRight(digits, "0")
	exponent.Add(&exponent, big.NewInt(int64(len(digits)-len(significand)-len(fraction))))
	if negative {
		significand = "-" + significand
	}
	if exponent.Sign() == 0 {
		return json.Number(significand)
	}
	return json.Number(significand + "e" + exponent.String())
}
