package core

// ProjectExport represents an exportable snapshot of a project.
//
// Tracks, Sequences and Config are additive: files written before they
// existed carry none of them and still import. Config is the project's
// own config file as a mapping, exactly as the file has it.
type ProjectExport struct {
	Version   string           `json:"version" yaml:"version"`
	ProjectID string           `json:"project_id" yaml:"project_id"`
	Tasks     []*Task          `json:"tasks" yaml:"tasks"`
	Tracks    []*ExportedTrack `json:"tracks,omitempty" yaml:"tracks,omitempty"`
	Logs      []*LogEntry      `json:"logs,omitempty" yaml:"logs,omitempty"`
	Sequences *ExportSequences `json:"sequences,omitempty" yaml:"sequences,omitempty"`
	Config    map[string]any   `json:"config,omitempty" yaml:"config,omitempty"`
}

// ExportSequences holds the project's next-allocation counters: the
// value the next created task (or track) receives.
type ExportSequences struct {
	NextTask  int64 `json:"next_task" yaml:"next_task"`
	NextTrack int64 `json:"next_track" yaml:"next_track"`
}

// TrackDocument is one regular file from a track's directory: Path is
// relative to that directory (slash-separated), Content its UTF-8 text.
type TrackDocument struct {
	Path    string `json:"path" yaml:"path"`
	Content string `json:"content" yaml:"content"`
}

// ExportedTrack is a track row plus the documents found in its directory.
// Documents is additive: files without it still import.
type ExportedTrack struct {
	Track     `yaml:",inline"`
	Documents []TrackDocument `json:"documents,omitempty" yaml:"documents,omitempty"`
}
