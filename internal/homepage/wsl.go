package homepage

// WSLView is the WSL of this Windows (doc 06 §44); without distributions,
// nothing shows.
type WSLView struct {
	Distros []WSLDistro
	Blocked string // what to do on Windows before
	Ask     bool   // the question of Início
}

// WSLDistro is one distribution.
type WSLDistro struct {
	Name     string
	On       bool // uses the configuration of Windows
	Pending  bool // a change did not get there yet
	NoAccess bool // its key does not open every file of the vault
	Error    string
}
