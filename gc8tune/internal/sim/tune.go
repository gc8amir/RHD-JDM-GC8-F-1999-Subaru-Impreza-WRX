// Package sim provides a made-up AE481-shaped tune and a simple engine and
// ECU simulation. Both exist so the tool can be tested and demonstrated
// without a car: the numbers are invented, follow no real calibration, and
// must never be flashed to an engine.
package sim

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"gc8tune/internal/defs"
)

// Marker is the text placed in the comments of every synthetic tune. The
// application refuses to write a draft from a tune that carries it.
const Marker = "SYNTHETIC DEMO DATA - NOT A CALIBRATION - DO NOT FLASH"

func lin(from, step float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = from + float64(i)*step
	}
	return out
}

// Axis breakpoints of the synthetic tune.
var synthAxes = map[string][]float64{
	"base_spark_rpm_index":     lin(800, 400, 16),
	"pe_rpm_index":             lin(800, 400, 16),
	"base_spark_map_index":     lin(0.50, 0.16, 16),
	"pe_load_index":            lin(0.10, 0.19, 16),
	"boost_target_rpm_index":   {2400, 2800, 3200, 3600, 4000, 4800, 5600, 6800},
	"wg_rpm_index":             {2400, 2800, 3200, 3600, 4000, 4800, 5600, 6800},
	"boost_target_tps_index":   {0, 15, 30, 45, 60, 70, 80, 90},
	"wg_tps_index":             {0, 15, 30, 45, 60, 70, 80, 90},
	"boost_target_iat_index":   lin(-20, 20, 8),
	"boost_error_index":        {20, 12, 6, 2},
	"coil_dwell_rpm_index":     lin(500, 500, 16),
	"coil_dwell_voltage_index": lin(4, 2, 8),
	"iat_comp_ratio_index":     lin(0, 40, 8),
	"sd_blend_ratio_index":     lin(0, 40, 8),
	"ve_map_index":             lin(0, 20, 16),
	"vdc_torque_index":         lin(0, 16, 16),
	"vdc_torque_ratio_index":   lin(0, 6.6, 16),
	"wideband_cal_index":       lin(0, 0.33, 16),
	"spark_fine_learn_rpm":     {600, 1200, 2000, 2800, 3800, 4800, 5600, 6400},
	"spark_fine_learn_load":    {0.60, 0.80, 1.00, 1.20, 1.45, 1.65, 1.85, 2.05},
}

// MAFBias is the bias of the synthetic MAF calibration, g/s.
const MAFBias = 16.5

// SynthAirflow is the final airflow of the synthetic MAF calibration at a
// sensor voltage, g/s.
func SynthAirflow(v float64) float64 {
	if v <= 0.6 {
		return 0
	}
	return 7.99 * math.Pow(v-0.6, 2.478)
}

func synthMAFStored(v float64) float64 {
	return MAFBias*math.Pow(math.Min(1, v/0.6), 0.8) + SynthAirflow(v)
}

func clamp(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }

func synthSparkBase(rpm, load float64) float64 {
	r := clamp((rpm-800)/6000, 0, 1)
	return clamp(14+12*r-(load-0.5)*(7-3*r), -3, 40)
}

func synthSparkLearned(rpm, load float64) float64 {
	if rpm < 2400 {
		return 0
	}
	return clamp((load-0.9)/0.7, 0, 1) * 5
}

func synthPE(rpm, load float64) float64 {
	l := 1.0
	switch {
	case load >= 2.6:
		l = 0.74
	case load >= 2.0:
		l = 0.78 - (load-2.0)/0.6*0.04
	case load >= 1.3:
		l = 1.0 - (load-1.3)/0.7*0.22
	}
	if rpm >= 5600 && l < 1 {
		l -= 0.01
	}
	return l
}

func synthBoostTarget(rpm, tps float64) float64 {
	if tps <= 0 {
		return 85
	}
	v := 100 + math.Pow(tps/90, 1.3)*115
	v *= 1 - 0.06*clamp((rpm-5600)/1200, 0, 1)
	return v
}

func synthWGBase(rpm, tps float64) float64 {
	if tps <= 0 {
		return 0
	}
	v := tps / 90 * 50
	if rpm < 3200 {
		v += 8 * tps / 90
	}
	return clamp(v, 0, 95)
}

// thermistor-style sensor curve from hot (low voltage) to cold.
func synthTempScale(i, n int) float64 {
	return math.Round(200 - 240*math.Pow(float64(i)/float64(n-1), 0.8))
}

func synthValue(d *defs.Map, r, c int, x, y float64) float64 {
	id := d.ID
	if ax, ok := synthAxes[id]; ok {
		return ax[c]
	}
	switch id {
	case "maf_scale":
		return synthMAFStored(x)
	case "maf_bias":
		return MAFBias
	case "maf_limit":
		return 350
	case "load_max":
		switch {
		case x < 2000:
			return 1.6
		case x < 2400:
			return 2.0
		case x < 2800:
			return 2.5
		}
		return 3.2
	case "fuel_base", "fuel_base_traction":
		return 100 - 2*math.Exp(-math.Pow((y-4400)/900, 2))
	case "pe_initial", "pe_final":
		return synthPE(y, x)
	case "pe_safe":
		if l := synthPE(y, x); l < 1 {
			return l - 0.02
		}
		return 1
	case "pe_enable_load":
		if x < 1200 {
			return 9.99
		}
		return 1.30
	case "pe_enable_tps":
		if x < 1200 {
			return 99.6
		}
		return 55
	case "pe_delay":
		return []float64{1, 1, 0, 0}[c]
	case "pe_delay_index":
		return []float64{2, 500, 2500, 5000}[c]
	case "base_spark_mt", "base_spark_at":
		return synthSparkBase(y, x)
	case "base_spark_aet":
		return synthSparkBase(y, x) - 5
	case "learned_spark_mt", "learned_spark_at":
		return synthSparkLearned(y, x)
	case "base_spark_coolant", "closed_throttle_spark_coolant_comp":
		return clamp((80-x)/20, 0, 6)
	case "spark_charge_temp":
		return clamp((40-x)/25, -3, 3)
	case "spark_charge_temp_map_min":
		return 272
	case "spark_charge_temp_rpm_min", "spark_cyl_rpm":
		return 12750
	case "closed_throttle_spark":
		return clamp(5+x/250, 5, 15)
	case "closed_throttle_spark_vss_max":
		return 60
	case "spark_min_rpm":
		return 1000
	case "spark_cyl_throttle":
		return []float64{0.8, 0.4}[c]
	case "coil_dwell_voltage":
		return clamp(10-(x-4)*0.6, 3, 10)
	case "coil_dwell_rpm":
		return clamp(100-(x-1000)/100, 50, 100)
	case "iam_init":
		return 0.5
	case "knock_retard_attack":
		return -2
	case "knock_retard_decay":
		return 0.8
	case "knock_retard_max":
		return -8
	case "knock_rpm_min":
		return []float64{1000, 975}[c]
	case "knock_sensitivity":
		return math.Round(16 + x/130)
	case "knock_sensitivity_low_load":
		return 0.8
	case "knock_sensitivity_low_load_factor":
		return 200
	case "knock_average_tolerance":
		return 2
	case "knock_sampling_start":
		return 20
	case "knock_sampling_duration":
		return 30
	case "knock_sensitivity_logging_rate":
		return 10
	case "boost_target":
		return synthBoostTarget(y, x)
	case "boost_target_baro_comp":
		return clamp(-45*(101.4-x)/48.2, -45, 0)
	case "boost_target_update_interval", "wg_update_interval":
		return 120
	case "wg_base":
		return synthWGBase(y, x)
	case "wg_max":
		if x <= 0 {
			return 0
		}
		return clamp(synthWGBase(y, x)+12, 0, 100)
	case "wg_max_baro_comp":
		return 18
	case "wg_max_iat_comp":
		return clamp((x-40)/10, -10, 0)
	case "wg_overboost_step", "wg_underboost_step":
		return []float64{12, 5, 1.6, 0.4}[c]
	case "wg_overboost_step_transition", "wg_underboost_step_transition":
		return []float64{6, 3, 1.6, 0.8}[c]
	case "wg_freq":
		return 15
	case "wastegate_enable", "stft_enable", "learning_enable", "dfco_enable", "cpc_enable_mt", "cpc_enable_at":
		return 1
	case "rev_limit":
		return []float64{6000, 7300, 7500, 7500, 7600}[c]
	case "rev_limit_spark":
		return -6
	case "boost_limit":
		return 150 + (x-53.2)/48.2*95
	case "speed_limit", "speed_limit_at", "speed_limit_boost":
		return 510
	case "launch_rev_limit":
		return []float64{7800, 8000, 8000, 8100}[c]
	case "idle_target_mt", "idle_target_at":
		return math.Round(clamp(1500-(x+40)*7, 750, 1500)/25) * 25
	case "idle_target_min_ac_mt", "idle_target_min_ac_at":
		return 800
	case "idle_target_min_steer":
		return []float64{800, 0}[c]
	case "idle_air_base_mt", "idle_air_base_at":
		return clamp(95-(x+40)*0.5, 30, 100)
	case "idle_air_rpm_mt", "idle_air_rpm_at":
		return clamp((x-1200)/400, 0, 12)
	case "idle_air_throttle_mt", "idle_air_throttle_at":
		return clamp(x/8, 0, 12)
	case "idle_air_startup_mt", "idle_air_startup_at":
		return clamp(30-(x+40)*0.2, 5, 30)
	case "idle_air_rad_fan":
		return 0.8
	case "idle_air_step_overspeed", "idle_air_step_overspeed_ac":
		return []float64{0, 0.05, 0.10, 0.20}[c]
	case "idle_air_step_underspeed", "idle_air_step_underspeed_ac":
		return []float64{0, 0.05, 0.07}[c]
	case "inj_pw_cranking":
		return clamp(40*math.Exp(-(x+40)/35), 2, 40)
	case "inj_pw_cranking_baro_factor":
		return clamp(-48*(101.4-x)/48.2, -48, 0)
	case "inj_pw_cranking_rpm_factor", "inj_pw_cranking_rpm_factor_b":
		return clamp(-(x-150)/12, -50, 0)
	case "inj_pw_cranking_rpm_factor_thresh", "fuel_startup_decay_ect":
		return []float64{-5, 55}[c]
	case "inj_pw_cranking_throttle_factor":
		return clamp(x*1.5, 0, 50)
	case "fuel_startup":
		return clamp(100-(x+40)*0.9, 10, 106)
	case "fuel_startup_closed_throttle":
		return 37.5
	case "fuel_startup_decay":
		return []float64{2.4, 2.7, 1.5}[c]
	case "fuel_ect":
		return clamp((70-x)*0.38, 0, 42)
	case "fuel_ect_rpm":
		return clamp(1100-math.Max(0, x)*4, 800, 1100)
	case "dfco_enable_rpm_a":
		return clamp(3400-(x+40)*14-float64(r)*300, 1600, 3400)
	case "dfco_enable_rpm_b":
		return clamp(3100-(x+40)*12-float64(r)*300, 1500, 3100)
	case "dfco_disable_rpm":
		return clamp(2900-(x+40)*12-float64(r)*100, 1300, 2900)
	case "dfco_vss_threshold":
		return []float64{24, 22, 16}[c]
	case "dfco_delay":
		return []float64{4, 4, 4, 0}[c]
	case "dfco_delay_rpm":
		return []float64{1600, 2400, 4000}[c]
	case "dfco_enable_rpm_neutral":
		return []float64{5600, 5100}[c] - float64(r)*500
	case "dfco_disable_rpm_neutral":
		return []float64{1500, 1250}[c]
	case "dfco_delay_neutral":
		return []float64{1500, 3500, 15000}[c]
	case "map_offset", "baro_offset":
		return -55
	case "map_slope", "baro_slope":
		return 66.5
	case "map_rpm_min":
		return 600
	case "ect_scale", "iat_scale":
		return synthTempScale(c, d.Cols())
	case "wideband_cal":
		return 0.68 + 0.045*float64(c)
	case "wideband_filter", "sd_blend_ratio_placeholder":
		return 100
	case "vss_failsafe":
		return 10
	case "ve_baro_comp", "ve_throttle_comp":
		return -100
	case "engine_disp":
		return 1998
	case "map_filter":
		return 99.61
	case "vdc_fuel_cut":
		return 37.5
	case "gear_ratios_mt":
		return []float64{math.Inf(1), 11.0, 7.1, 5.2, 3.9}[c]
	case "gear_ratios_at":
		return []float64{math.Inf(1), 11.0, 7.1, 5.2}[c]
	case "fan_temp":
		return []float64{92, 96}[c] - float64(r)*3
	case "fp_duty_pw":
		return []float64{10.0, 9.7}[c] - float64(r)*3
	case "inj_latency_offset":
		return 2.0
	case "inj_latency_slope":
		return 0.1
	}
	return 0
}

// TuneOptions adjusts the synthetic tune.
type TuneOptions struct {
	Author   string
	Comments string // appended after the marker
}

// Tune returns the bytes of a synthetic tune in the exact layout of a real
// .tune file, with every map of the AE481 definitions present.
func Tune(opt TuneOptions) []byte {
	d := defs.AE481()
	maps := append([]*defs.Map(nil), d.Maps...)
	sort.Slice(maps, func(i, j int) bool { return maps[i].ID < maps[j].ID })
	var b strings.Builder
	author := opt.Author
	if author == "" {
		author = "gc8tune simulator"
	}
	comments := Marker
	if opt.Comments != "" {
		comments += "\r\n" + opt.Comments
	}
	esc := func(s string) string {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		s = strings.ReplaceAll(s, "\r", `\r`)
		return strings.ReplaceAll(s, "\n", `\n`)
	}
	b.WriteString("{\r\n \".cal_id\": \"" + d.Calibration + "\",\r\n \".car_id\": \"" + d.Cars[0] + "\",\r\n \".meta\": {\r\n  \"Author\": \"" + esc(author) + "\",\r\n  \"Comments\": \"" + esc(comments) + "\"\r\n },\r\n \".rom_id\": \"" + d.Rom + "\",\r\n \".version\": \"1.6.13.2\",\r\n \"maps\": [\r\n")
	for i, m := range maps {
		var xs, ys []float64
		if m.X != nil {
			xs = m.X.Values
		}
		if m.Y != nil {
			ys = m.Y.Values
		}
		if m.X != nil && m.X.Kind == defs.KindIndex {
			xs = synthAxes[m.X.MapID]
		}
		if m.Y != nil && m.Y.Kind == defs.KindIndex {
			ys = synthAxes[m.Y.MapID]
		}
		b.WriteString("  {\r\n   \"data\": [\r\n")
		for r := 0; r < m.Rows(); r++ {
			b.WriteString("    \"")
			for c := 0; c < m.Cols(); c++ {
				if c > 0 {
					b.WriteString(", ")
				}
				x, y := math.NaN(), math.NaN()
				if xs != nil {
					x = xs[c]
				}
				if ys != nil {
					y = ys[r]
				}
				b.WriteString(format(synthValue(m, r, c, x, y), m.Dec))
			}
			b.WriteString("\"")
			if r < m.Rows()-1 {
				b.WriteString(",")
			}
			b.WriteString("\r\n")
		}
		b.WriteString("   ],\r\n   \"id\": \"" + m.ID + "\",\r\n   \"units\": \"" + m.Units + "\"\r\n  }")
		if i < len(maps)-1 {
			b.WriteString(",")
		}
		b.WriteString("\r\n")
	}
	b.WriteString(" ]\r\n}")
	return []byte(b.String())
}

func format(v float64, dec int) string {
	if math.IsInf(v, 1) {
		return "inf"
	}
	s := strconv.FormatFloat(v, 'f', dec, 64)
	if strings.Trim(s, "-0.") == "" {
		s = strings.TrimPrefix(s, "-")
	}
	return s
}
