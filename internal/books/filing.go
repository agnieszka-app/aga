package books

// a filing is a declaration file aga writes for a month and keeps under jpk/
// with a record: JPK_V7M, VAT-UE. Every record starts with a FilingHeader;
// each kind adds what it carries.

// the status of a filing: written, or confirmed as filed
const (
	FilingGenerated = "generated"
	FilingFiled     = "filed"
)

// how a filing was confirmed as filed
const (
	FiledByClose = "close"
	FiledByAmend = "amend"
	FiledByMark  = "mark"
)

// FilingHeader is what every filing record holds: which month and version it
// is, whether it was filed, and the hash of the bytes written. A file is
// generated until confirmed as filed, by period close or amend or by --filed;
// a filed file is never rewritten.
type FilingHeader struct {
	Schema  string `json:"schema"`
	Period  Month  `json:"period"`
	Version int    `json:"version"`
	Status  string `json:"status"`
	FiledBy string `json:"filed_by,omitempty"`
	FiledOn Date   `json:"filed_on,omitzero"`
	// WrittenOn is the day the file was written
	WrittenOn Date `json:"written_on"`
	// SHA256 is the hash of the file's bytes
	SHA256 string `json:"sha256"`
	// InputsHash is the books' inputs when the file was written; provenance
	// only, as any input changes it
	InputsHash string `json:"inputs_hash"`
}

// Header returns the header; records embedding it get the method
func (h FilingHeader) Header() FilingHeader { return h }

// IsFiled reports a file confirmed as filed
func (h FilingHeader) IsFiled() bool { return h.Status == FilingFiled }

// MarkFiled confirms the file as filed by close, amend or mark on day
func (h *FilingHeader) MarkFiled(by string, day Date) {
	h.Status, h.FiledBy, h.FiledOn = FilingFiled, by, day
}

// FilingRecord is the record of one filing
type FilingRecord interface {
	Header() FilingHeader
}

// CurrentFiling returns the newest of a month's records, oldest first
func CurrentFiling[R FilingRecord](recs []R) (R, bool) {
	if len(recs) == 0 {
		var zero R
		return zero, false
	}
	return recs[len(recs)-1], true
}

// NextFilingVersion returns the version the next file of a month takes: the
// current candidate's, which it replaces, or the one after the last filed
func NextFilingVersion[R FilingRecord](recs []R) int {
	current, ok := CurrentFiling(recs)
	switch {
	case !ok:
		return 1
	case current.Header().IsFiled():
		return current.Header().Version + 1
	default:
		return current.Header().Version
	}
}

// LastFiled returns the newest filed record that satisfies keep
func LastFiled[R FilingRecord](recs []R, keep func(R) bool) (R, bool) {
	for i := len(recs) - 1; i >= 0; i-- {
		if recs[i].Header().IsFiled() && (keep == nil || keep(recs[i])) {
			return recs[i], true
		}
	}
	var zero R
	return zero, false
}
