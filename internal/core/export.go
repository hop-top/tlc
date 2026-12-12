package core

// ProjectExport represents an exportable snapshot of a project.
//
// Tracks and Sequences are additive: files written before they existed
// carry neither and still import.
type ProjectExport struct {
	Version   string           `json:"version" yaml:"version"`
	ProjectID string           `json:"project_id" yaml:"project_id"`
	Tasks     []*Task          `json:"tasks" yaml:"tasks"`
	Tracks    []*Track         `json:"tracks,omitempty" yaml:"tracks,omitempty"`
	Logs      []*LogEntry      `json:"logs,omitempty" yaml:"logs,omitempty"`
	Sequences *ExportSequences `json:"sequences,omitempty" yaml:"sequences,omitempty"`
}

// ExportSequences holds the project's next-allocation counters: the
// value the next created task (or track) receives.
type ExportSequences struct {
	NextTask  int64 `json:"next_task" yaml:"next_task"`
	NextTrack int64 `json:"next_track" yaml:"next_track"`
}
