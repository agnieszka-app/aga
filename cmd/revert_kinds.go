package cmd

import "strings"

// revertKind is what aga revert may do with one commit of the books
type revertKind int

const (
	// kindUndoable is a change aga can take back and redo
	kindUndoable revertKind = iota
	// kindKept is a change a revert keeps as it is: a send to KSeF, or the
	// books' KSeF credentials; it is listed but never undone
	kindKept
	// kindStop ends the list: what was filed with the offices (a close, an
	// amend, a filed file, the JPK_EWP), the books' start, or a commit aga
	// cannot place
	kindStop
	// kindOutside is a commit aga did not make (a hand commit, a merge); it
	// ends the list unless --force
	kindOutside
)

// configPrefix starts the subjects of config language and ksef config
const configPrefix = "config: "

// the command word of every subject aga writes, by prefix; a word missing
// here under an aga prefix ends the list, so a new command is never undone
// before it is placed in this table
var revertWords = map[string]map[string]revertKind{
	booksPrefix: {
		"replay": kindUndoable, "params": kindUndoable, "import": kindUndoable, "import-purchase": kindUndoable,
		"pay": kindUndoable, "unpay": kindUndoable, "set-rate": kindUndoable, "set-fx": kindUndoable, "set-ksef": kindUndoable,
		"set-entered": kindUndoable, "set-pit": kindUndoable, "fx-fetch": kindUndoable, "zus-paid": kindUndoable,
		"zus-status": kindUndoable, "vat-status": kindUndoable, "zus-holiday": kindUndoable, "pit-method": kindUndoable, "health-mode": kindUndoable, "health-declared": kindUndoable,
		"vat-refund": kindUndoable, "adjust": kindUndoable, "correct": kindUndoable, "buyer-status": kindUndoable,
		"jpk-v7m": kindUndoable, "jpk-v7k": kindUndoable, "vat-ue": kindUndoable, "vat-9m": kindUndoable, "zus-dra": kindUndoable, "revert": kindUndoable,
		// writing the JPK_EWP is sending it (books jpk-ewp), so it is filed
		"init": kindStop, "close": kindStop, "amend": kindStop, "jpk-ewp": kindStop,
	},
	invoicePrefix: {
		"setup": kindUndoable, "client": kindUndoable, "profile": kindUndoable, "draft": kindUndoable,
		"replace": kindUndoable, "delete": kindUndoable, "fetch": kindUndoable, "book": kindUndoable,
		"skip": kindUndoable, "unskip": kindUndoable, "correct": kindUndoable,
		"issue": kindKept,
	},
	configPrefix: {
		"language": kindUndoable,
		"ksef":     kindKept,
	},
}

// subjectKind sorts a commit by its subject alone and returns its prefix and
// command word; the walk also keeps any change that records a send
func subjectKind(subject string) (kind revertKind, prefix, word string) {
	for p := range revertWords {
		rest, ok := strings.CutPrefix(subject, p)
		if !ok {
			continue
		}
		if strings.HasSuffix(rest, " filed") {
			return kindStop, p, commandWord(rest)
		}
		word = commandWord(rest)
		if k, known := revertWords[p][word]; known {
			return k, p, word
		}
		return kindStop, p, word
	}
	return kindOutside, "", ""
}

// commandWord is the first word of a subject after its prefix, without the
// colon of "fx-fetch: store exchange differences"
func commandWord(rest string) string {
	word, _, _ := strings.Cut(rest, " ")
	return strings.TrimSuffix(word, ":")
}
