package jpkewp4schema

import (
	"regexp"
	"sync"
)

var (
	codesOnce sync.Once
	codes     map[string]bool
)

// TaxOfficeCodes returns the tax office codes (kody urzędów skarbowych) of the
// dictionary KodUrzedu is checked against
func TaxOfficeCodes() map[string]bool {
	codesOnce.Do(func() {
		data, err := FS.ReadFile("KodyUrzedowSkarbowych_v8-0E.xsd")
		if err != nil {
			panic(err) // embedded at build time
		}
		codes = map[string]bool{}
		for _, m := range regexp.MustCompile(`<xsd:enumeration value="(\d{4})"`).FindAllSubmatch(data, -1) {
			codes[string(m[1])] = true
		}
	})
	return codes
}
