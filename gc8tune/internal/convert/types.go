// Package convert builds an offline editor workspace from the engineering
// values in a Lambda tune. Its binary is synthetic and must never be sent to
// an ECU. It contains neither native ECU addresses nor executable firmware.
package convert

import "gc8tune/internal/autotune"

const (
	// MaxSourceSize and MaxZIPSize bound untrusted inputs before parsing them.
	MaxSourceSize = 4 << 20
	MaxZIPSize    = 16 << 20
	// WorkspaceSize is deliberately not the size of a native ECU image.
	WorkspaceSize = (1 << 20) + 257
	MaxEditedSize = WorkspaceSize

	// Alternate names make the limits convenient for command-line callers.
	MaxSourceBytes = MaxSourceSize
	MaxBundleBytes = MaxZIPSize
	ImageSize      = WorkspaceSize

	FormatVersion = 1
	headerSize    = 4096
	identityAt    = 256
	maxMaps       = 2048
	maxValues     = 65536
	maxDecimals   = 12
)

// Summary describes the exact source and the scope available for editing.
type Summary struct {
	SourceSHA256  string   `json:"sourceSHA256"`
	WorkspaceID   string   `json:"workspaceID"`
	CalibrationID string   `json:"calibrationID"`
	ROMID         string   `json:"romID"`
	CarID         string   `json:"carID"`
	Maps          int      `json:"maps"`
	EditableMaps  int      `json:"editableMaps"`
	LockedMaps    int      `json:"lockedMaps"`
	Values        int      `json:"values"`
	Warnings      []string `json:"warnings"`
}

// Change names one cell, with zero-based row and column indices. Requested is
// the decoded float32 value; After is the exact token written to the tune.
type Change struct {
	MapID     string `json:"mapID"`
	Row       int    `json:"row"`
	Column    int    `json:"column"`
	Before    string `json:"before"`
	Requested string `json:"requested"`
	After     string `json:"after"`
	Units     string `json:"units"`
	IsAxis    bool   `json:"isAxis"`
	Rounded   bool   `json:"rounded"`
}

// Review binds the changed cells, exact input/output hashes and static draft
// checks. Findings do not constitute evidence from an engine run.
type Review struct {
	Summary      Summary            `json:"summary"`
	Changes      []Change           `json:"changes"`
	Warnings     []string           `json:"warnings"`
	Findings     []autotune.Finding `json:"findings"`
	ReviewSHA256 string             `json:"reviewSHA256"`
	EditedSHA256 string             `json:"editedSHA256"`
	OutputSHA256 string             `json:"outputSHA256"`
}

// AxisLayout describes an axis in workspace coordinates only. An index axis
// shares its backing bytes with MapID. Other axes are immutable on import.
type AxisLayout struct {
	Name     string   `json:"name"`
	Units    string   `json:"units"`
	Kind     string   `json:"kind"`
	MapID    string   `json:"mapID,omitempty"`
	Offset   int      `json:"offset"`
	Count    int      `json:"count"`
	Editable bool     `json:"editable"`
	Ordinal  bool     `json:"ordinal"`
	Labels   []string `json:"labels,omitempty"`
}

// MapLayout gives a map's row-major, big-endian float32 span. The offsets are
// allocated by this converter; they are not addresses in any ECU.
type MapLayout struct {
	MapID      string      `json:"mapID"`
	Name       string      `json:"name"`
	Category   string      `json:"category"`
	Units      string      `json:"units"`
	Rows       int         `json:"rows"`
	Columns    int         `json:"columns"`
	Offset     int         `json:"offset"`
	ByteLength int         `json:"byteLength"`
	Editable   bool        `json:"editable"`
	LockReason string      `json:"lockReason"`
	IsAxis     bool        `json:"isAxis"`
	XAxis      *AxisLayout `json:"xAxis,omitempty"`
	YAxis      *AxisLayout `json:"yAxis,omitempty"`
}

// Manifest records content hashes and the source-derived layout. Import
// rebuilds it from source.tune; editable flags or offsets supplied by a user
// are never trusted to authorize an edit. Hashes detect content changes, not
// the identity of an author: this format is not a digital signature.
type Manifest struct {
	Format           string            `json:"format"`
	Version          int               `json:"version"`
	Synthetic        bool              `json:"synthetic"`
	Flashable        bool              `json:"flashable"`
	ByteOrder        string            `json:"byteOrder"`
	StorageType      string            `json:"storageType"`
	WorkspaceSize    int               `json:"workspaceSize"`
	HeaderSize       int               `json:"headerSize"`
	SourceSHA256     string            `json:"sourceSHA256"`
	DefinitionSHA256 string            `json:"definitionSHA256"`
	WorkspaceSHA256  string            `json:"workspaceSHA256"`
	ManifestSHA256   string            `json:"manifestSHA256"`
	Summary          Summary           `json:"summary"`
	Maps             []MapLayout       `json:"maps"`
	Members          map[string]string `json:"members"`
}
