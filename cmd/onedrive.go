package cmd

import (
	"os"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// the variables Windows sets to the OneDrive folders it syncs; Windows 11
// moves Documents into OneDrive, where people often put a new folder
var oneDriveVars = []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"}

// oneDriveFolder is the OneDrive folder holding abs, when one does
func oneDriveFolder(abs string) (string, bool) {
	for _, name := range oneDriveVars {
		if folder := os.Getenv(name); folder != "" {
			if _, ok := within(folder, abs); ok {
				return folder, true
			}
		}
	}
	return "", false
}

// oneDriveWarning says that books in abs, inside OneDrive, belong elsewhere;
// "" when abs is not in OneDrive
func oneDriveWarning(abs string) string {
	folder, ok := oneDriveFolder(abs)
	if !ok {
		return ""
	}
	return i18n.Sprintf("%s is inside OneDrive (%s), which syncs .git and can lock its files or make conflicting copies: keep the books in a directory outside OneDrive", abs, folder)
}
