package logdata

import "strings"

// Canonical channel keys. Every analysis in this tool works on these keys and
// on the fixed units listed with them; importers convert whatever a log file
// uses into this vocabulary.
const (
	RPM                  = "rpm"                    // engine speed, rpm
	Load                 = "load"                   // engine load, g/rev
	MAF                  = "maf"                    // mass airflow, g/s
	MAFVolts             = "maf_v"                  // MAF sensor voltage, V
	MAP                  = "map"                    // manifold absolute pressure, kPa
	Boost                = "boost"                  // manifold pressure relative to atmosphere, kPa
	SeaLevelBoost        = "sea_level_boost"        // manifold pressure relative to a fixed 101.325 kPa, kPa
	Baro                 = "baro"                   // atmospheric pressure, kPa
	TPS                  = "tps"                    // throttle opening, %
	ECT                  = "ect"                    // coolant temperature, °C
	IAT                  = "iat"                    // intake air temperature, °C
	Battery              = "batt"                   // battery voltage, V
	Speed                = "vss"                    // vehicle speed, km/h
	Gear                 = "gear"                   // gear number
	Ignition             = "ign"                    // total ignition timing, ° BTDC
	Knock                = "knock"                  // feedback knock correction, ° (negative = retard)
	FineKnock            = "fine_knock"             // fine learning knock correction, °
	IAM                  = "iam"                    // ignition advance multiplier, 0..1
	STFT                 = "stft"                   // short-term fuel correction, %
	LTFT                 = "ltft"                   // long-term fuel learning, %
	Lambda               = "lambda"                 // measured lambda (wideband)
	ControllerLambda     = "controller_lambda"      // named wideband controller, pending verification
	UnspecifiedLambda    = "unspecified_lambda"     // generic or manually designated mixture reading
	FrontLambda          = "front_af_lambda"        // ECU-converted front sensor, pending wiring and curve verification
	DiagnosticLambda     = "ssm_front_lambda"       // unverified diagnostic A/F signal
	LambdaTarget         = "lambda_target"          // commanded lambda
	FrontControllerVolts = "front_controller_volts" // projectLAMBDA filtered wideband input voltage
	O2Front              = "o2"                     // front narrow-band O2 sensor, V
	InjPW                = "inj_pw"                 // injector pulse width, ms
	InjDuty              = "inj_duty"               // injector duty cycle, %
	WGDuty               = "wg_duty"                // wastegate / boost solenoid duty, %
	BoostTarget          = "boost_target"           // target manifold absolute pressure, kPa
	KnockLevel           = "knock_level"            // knock sensor signal level, raw
	WGIntegral           = "wg_integral"            // wastegate duty correction added by the boost control, %
	WGMaxDuty            = "wg_max"                 // wastegate duty ceiling in effect, %
	IgnBase              = "ign_base"               // ignition timing from the base maps before corrections, °BTDC
	IdleDuty             = "idle_duty"              // idle air valve duty, %
	IdleSwitch           = "idle_sw"                // closed-throttle (idle) switch, 0/1
	NeutralSw            = "neutral_sw"             // neutral position switch, 0/1
)

// Info describes a canonical channel.
type Info struct {
	Key   string
	Name  string
	Units string
}

// Known lists the canonical channels in display order.
var Known = []Info{
	{RPM, "Engine speed", "rpm"},
	{Load, "Engine load", "g/rev"},
	{MAF, "Mass airflow", "g/s"},
	{MAFVolts, "MAF sensor voltage", "V"},
	{MAP, "Manifold absolute pressure", "kPa"},
	{Boost, "Boost (relative)", "kPa"},
	{SeaLevelBoost, "Manifold pressure relative to sea level", "kPa"},
	{Baro, "Atmospheric pressure", "kPa"},
	{TPS, "Throttle opening", "%"},
	{ECT, "Coolant temperature", "°C"},
	{IAT, "Intake air temperature", "°C"},
	{Battery, "Battery voltage", "V"},
	{Speed, "Vehicle speed", "km/h"},
	{Gear, "Gear", ""},
	{Ignition, "Ignition timing", "°BTDC"},
	{Knock, "Knock correction", "°"},
	{FineKnock, "Fine learning knock correction", "°"},
	{IAM, "Ignition advance multiplier", ""},
	{STFT, "Fuel correction (short term)", "%"},
	{LTFT, "Fuel learning (long term)", "%"},
	{Lambda, "Lambda (wideband)", "λ"},
	{ControllerLambda, "External controller lambda", "λ"},
	{UnspecifiedLambda, "Unidentified lambda", "λ"},
	{FrontLambda, "Front A/F sensor lambda", "λ"},
	{DiagnosticLambda, "Diagnostic front A/F signal", "λ"},
	{LambdaTarget, "Lambda target", "λ"},
	{FrontControllerVolts, "Front controller input voltage (filtered)", "V"},
	{O2Front, "Front O2 sensor", "V"},
	{InjPW, "Injector pulse width", "ms"},
	{InjDuty, "Injector duty cycle", "%"},
	{WGDuty, "Wastegate duty", "%"},
	{BoostTarget, "Boost target (absolute)", "kPa"},
	{KnockLevel, "Knock signal level", ""},
	{WGIntegral, "Wastegate duty correction", "%"},
	{WGMaxDuty, "Wastegate duty limit", "%"},
	{IgnBase, "Ignition timing, base", "°BTDC"},
	{IdleDuty, "Idle valve duty", "%"},
	{IdleSwitch, "Idle switch", ""},
	{NeutralSw, "Neutral switch", ""},
}

// InfoFor returns the description of a canonical key.
func InfoFor(key string) (Info, bool) {
	for _, k := range Known {
		if k.Key == key {
			return k, true
		}
	}
	return Info{}, false
}

// aliases maps normalised column names to canonical keys. Names are compared
// after Normalize, so case, spaces and punctuation do not matter. The list
// covers the wording used by SSM-based loggers; anything not listed stays
// available under its original name and can be mapped by the user.
var aliases = map[string]string{}

func alias(key string, names ...string) {
	for _, n := range names {
		aliases[Normalize(n)] = key
	}
}

func init() {
	// Every canonical key and display name maps to itself, so that logs
	// written by this tool read back unchanged.
	for _, k := range Known {
		alias(k.Key, k.Key, k.Name)
	}
	alias(RPM, "rpm", "engine speed", "engine rpm", "eng speed", "revs")
	// "Engine load (calculated)" of the standard diagnostic parameter list is
	// a percentage, a different quantity from load in g/rev; it is not an
	// alias on purpose.
	alias(Load, "load", "engine load", "engine load g/rev", "load g/rev", "g/rev", "airflow per rev", "mass airflow per rev")
	alias(MAF, "maf", "mass airflow", "mass air flow", "air flow", "airflow", "maf g/s", "mass airflow rate")
	alias(MAFVolts, "maf voltage", "maf sensor voltage", "mass airflow sensor voltage", "mass air flow sensor voltage", "maf v", "maf volts", "air flow sensor voltage", "airflow sensor voltage")
	alias(MAP, "map", "manifold absolute pressure", "manifold pressure", "manifold pressure absolute", "intake manifold absolute pressure", "manifold abs pressure")
	alias(Boost, "boost", "manifold relative pressure", "manifold relative pressure corrected", "manifold relative pressure direct", "boost pressure", "relative manifold pressure", "manifold gauge pressure")
	// E21 is a CSV label for a fixed sea-level datum, independent of whether
	// this car exposes the source parameter for live polling.
	alias(SeaLevelBoost, "Manifold Relative Sea Level Pressure (Direct)*")
	alias(Baro, "baro", "atmospheric pressure", "barometric pressure", "atmosphere pressure", "atm pressure")
	alias(TPS, "tps", "throttle", "throttle opening angle", "throttle position", "throttle opening", "throttle angle", "throttle plate angle", "throttle sensor")
	alias(ECT, "ect", "coolant temperature", "coolant temp", "engine coolant temperature", "water temperature", "water temp")
	alias(IAT, "iat", "intake air temperature", "intake air temp", "intake temp", "intake temperature", "air temperature", "charge temperature", "intake manifold temperature")
	alias(Battery, "battery voltage", "battery", "batt", "ecu voltage", "system voltage", "control module voltage")
	alias(Speed, "vehicle speed", "speed", "vss", "road speed")
	alias(Gear, "gear", "gear position", "gear calculated", "current gear")
	alias(Ignition, "ignition timing", "ignition total timing", "ignition advance", "total timing", "spark advance", "timing", "ignition", "spark timing", "final ignition timing", "ignition timing total")
	// Not aliases on purpose: "knock correction advance" and "learned
	// ignition timing". Loggers use those names for the whole advance the
	// knock control is adding (positive when there is no knock), which is
	// neither the feedback retard nor the fine learning value.
	alias(Knock, "knock correction", "feedback knock correction", "knock retard", "fbkc", "knock feedback", "knock correction feedback", "knock feedback correction")
	alias(FineKnock, "fine learning knock correction", "fine knock learn", "flkc", "fine learning", "learned knock correction", "knock learning", "fine learn knock correction", "knock learned correction")
	alias(IAM, "iam", "ignition advance multiplier", "advance multiplier", "ignition advance multiplier 4 byte", "ignition advance multiplier 1 byte", "dynamic advance multiplier", "dam")
	alias(STFT, "stft", "a/f correction #1", "af correction 1", "a/f correction 1", "a/f correction", "af correction", "short term fuel trim", "short term fuel trim b1", "fuel trim short term", "fuel correction", "air fuel correction 1", "air/fuel correction #1")
	alias(LTFT, "ltft", "a/f learning #1", "af learning 1", "a/f learning 1", "a/f learning", "af learning", "long term fuel trim", "long term fuel trim b1", "fuel trim long term", "fuel learning", "air fuel learning 1", "air/fuel learning #1")
	alias(UnspecifiedLambda, "lambda", "afr", "a/f ratio", "air fuel ratio", "measured lambda", "lambda measured", "oxygen sensor lambda", "lambda ratio")
	// Older live recordings used the canonical display name "Lambda (wideband)".
	alias(DiagnosticLambda, "Lambda (wideband)")
	alias(ControllerLambda, "wideband", "wideband lambda", "wideband o2", "wideband a/f", "wideband afr", "wbo2")
	alias(FrontLambda, "a/f sensor #1", "af sensor 1", "a/f sensor 1")
	alias(LambdaTarget, "lambda target", "target lambda", "commanded lambda", "fuel target", "commanded fuel final", "commanded afr", "target afr", "afr target", "primary open loop map enrichment final", "final fueling base", "lambda commanded", "pe target", "power enrichment target")
	alias(O2Front, "front o2", "front o2 sensor", "front o2 sensor #1", "o2 sensor", "o2", "front oxygen sensor", "o2 sensor #1", "front o2 voltage")
	alias(InjPW, "injector pulse width", "ipw", "fuel injector #1 pulse width", "fuel injector 1 pulse width", "injector pw", "injection pulse width", "fuel injection #1 pulse width", "injector pulsewidth", "pulse width")
	alias(InjDuty, "injector duty cycle", "idc", "injector duty", "inj duty")
	alias(WGDuty, "wastegate duty", "primary wastegate duty cycle", "wastegate duty cycle", "boost solenoid duty", "wg duty", "turbo boost control solenoid duty", "boost control duty", "primary wastegate duty", "wastegate solenoid duty", "boost duty")
	alias(BoostTarget, "boost target", "target boost", "target manifold pressure", "boost target absolute", "target boost pressure", "manifold pressure target")
	// Channel names as the projectLAMBDA logger writes them for this car.
	alias(MAFVolts, "mass air flow voltage")
	alias(Ignition, "ignition advance")
	alias(IgnBase, "ignition advance - base", "base ignition advance", "ignition base timing")
	alias(Knock, "knock retard")
	alias(FineKnock, "ignition advance - fine learn", "fine learn")
	alias(STFT, "fuel trim - short term", "fuel trim - short term #1")
	alias(LTFT, "fuel trim - long term", "fuel trim - long term #1")
	alias(FrontControllerVolts, "oxygen sensor voltage - front #2")
	alias(O2Front, "oxygen sensor voltage - front", "oxygen sensor voltage - front #1")
	alias(FrontLambda, "air/fuel sensor #1", "air/fuel sensor 1")
	// A wideband controller logged beside the ECU through that program's
	// auxiliary input. With several sensors on one controller only the
	// first is taken; the others stay available under their own names.
	alias(ControllerLambda, "aem lambda ratio", "aem lambda ratio (lambda mode)",
		"innovate lambda ratio 1", "innovate lambda ratio", "plx lambda ratio", "zt-2 lambda ratio")
	alias(LambdaTarget, "power mode - fuel ratio target", "fuel ratio target")
	alias(WGDuty, "wastegate duty cycle")
	alias(WGMaxDuty, "wastegate duty cycle - max", "wastegate duty max")
	alias(WGIntegral, "wastegate duty integral", "wastegate integral", "boost integral", "turbo dynamics integral")
	alias(IdleDuty, "idle duty cycle", "idle air control duty", "isc duty")
	alias(IdleSwitch, "idle switch", "closed throttle switch")
	alias(NeutralSw, "neutral position switch", "neutral switch")
	alias(KnockLevel, "knock cumulative noise - bank 1", "knock cumulative noise")
	alias(Battery, "system voltage")
	alias(TPS, "throttle position")
	alias(MAF, "mass air flow")
	alias(KnockLevel, "knock level", "knock sensor level", "knock sensor", "knock sum", "knock signal level")
}

// Normalize reduces a column name to lower-case letters, digits and the
// characters '#' and '/', so that "A/F Correction #1" and "a/f correction #1"
// compare equal while "A/F Learning #1" and "#2" stay distinct.
func Normalize(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '#', r == '/':
			b.WriteRune(r)
		}
	}
	return b.String()
}

// KeyFor returns the canonical key for a column name, or "".
func KeyFor(name string) string { return aliases[Normalize(name)] }

// RegisterAlias adds a user-defined column name for a canonical key.
func RegisterAlias(name, key string) { aliases[Normalize(name)] = key }
