package request

import "github.com/wailsapp/wails/v3/pkg/application"

// Dialogs are the system file choosers, answering with the chosen path or with "" when the user
// closed the dialog. The desktop host implements them; drafts and history take only this much of
// it, so the request feature does not depend on windows.
type Dialogs interface {
	OpenFile(title string, filters ...application.FileFilter) (string, error)
	OpenFolder(title string) (string, error)
	SaveFile(title, suggestedName string, filters ...application.FileFilter) (string, error)
}
