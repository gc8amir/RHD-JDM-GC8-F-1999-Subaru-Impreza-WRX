package logdata

const ssmMarker = "# gc8tune recording source: SSM2"

// ssmRecordingNote follows the source marker each time a recording is imported.
const ssmRecordingNote = "Recorded over the diagnostic link, which reads a few values several times a second. " +
	"The diagnostic knock signal at 0x22 and front A/F signal at 0x46 are display-only; their calibration on this ECU is unverified, " +
	"and the advance multiplier and the fine learning value are not part of the recording. " +
	"For knock work, prefer a projectLAMBDA log of the same drive."

func isWidebandCandidate(key string) bool {
	return key == ControllerLambda || key == UnspecifiedLambda || key == FrontLambda
}

// QualifiedWideband returns an analysis view. Imports retain the original
// column and provenance for plots, remapping, and later reviews. A verified
// front-channel reading is ECU-converted and shares its sensor with the
// simulated front oxygen voltage. Only an external controller is independent.
func (l *Log) QualifiedWideband(tuneFingerprint string) *Log {
	if l.SourceSHA == "" {
		// Models and test fixtures supply their own measured channel directly.
		return l
	}
	if l.SSMRecording || tuneFingerprint == "" || l.WidebandTune != tuneFingerprint ||
		l.WidebandDelay == nil || !(*l.WidebandDelay >= 0 && *l.WidebandDelay <= 2) {
		return l.withoutQualifiedLambda()
	}
	key := l.WidebandKey
	if !isWidebandCandidate(key) || (key == FrontLambda) == l.ExternalWideband {
		return l.withoutQualifiedLambda()
	}
	c := l.Channel(key)
	if c == nil || c.Derived || normUnit(c.SrcUnits) == "" {
		return l.withoutQualifiedLambda()
	}
	out := *l.withoutQualifiedLambda()
	out.Channels = append([]*Channel(nil), out.Channels...)
	out.byKey = nil
	if key == FrontLambda {
		for i, ch := range out.Channels {
			if ch.Key == O2Front {
				front := *ch
				front.Derived = true
				front.Note = "simulated narrowband voltage from the verified front wideband sensor"
				out.Channels[i] = &front
			}
		}
	}
	measured := *c
	measured.Key = Lambda
	out.Add(&measured)
	return &out
}

func (l *Log) withoutQualifiedLambda() *Log {
	if !l.Has(Lambda) {
		return l
	}
	out := *l
	out.Channels = nil
	out.byKey = nil
	for _, c := range l.Channels {
		if c.Key != Lambda {
			out.Channels = append(out.Channels, c)
		}
	}
	return &out
}
