package convert

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"

	"gc8tune/internal/defs"
)

// These definitions describe only the synthetic file layout generated here.
// RomRaider uses its own float storage type and DecimalFormat syntax;
// EcuFlash uses named scalings and printf-style formats. No native definition
// or ECU address is adapted or inferred by either emitter.
type xmlNode struct {
	name     string
	attrs    []xml.Attr
	text     string
	children []xmlNode
}

func node(name string, attrs ...string) xmlNode {
	n := xmlNode{name: name}
	for i := 0; i+1 < len(attrs); i += 2 {
		n.attrs = append(n.attrs, xml.Attr{Name: xml.Name{Local: attrs[i]}, Value: attrs[i+1]})
	}
	return n
}

func textNode(name, value string, attrs ...string) xmlNode {
	n := node(name, attrs...)
	n.text = value
	return n
}

func (n xmlNode) emit(e *xml.Encoder) error {
	start := xml.StartElement{Name: xml.Name{Local: n.name}, Attr: n.attrs}
	if err := e.EncodeToken(start); err != nil {
		return err
	}
	if n.text != "" {
		if err := e.EncodeToken(xml.CharData(n.text)); err != nil {
			return err
		}
	}
	for _, child := range n.children {
		if err := child.emit(e); err != nil {
			return err
		}
	}
	return e.EncodeToken(start.End())
}

func encodeXML(root xmlNode) ([]byte, error) {
	var out bytes.Buffer
	out.WriteString(xml.Header)
	e := xml.NewEncoder(&out)
	e.Indent("", "  ")
	if err := e.EncodeToken(xml.Comment(" " + workspaceWarning + ". Offline engineering-value editor definition only. ")); err != nil {
		return nil, err
	}
	if err := root.emit(e); err != nil {
		return nil, err
	}
	if err := e.Flush(); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

func romIdentity(b *bundle) xmlNode {
	n := node("romid")
	n.children = []xmlNode{
		textNode("xmlid", b.manifest.Summary.WorkspaceID),
		textNode("internalidaddress", address(identityAt)),
		textNode("internalidstring", b.manifest.Summary.WorkspaceID),
		textNode("ecuid", "SYNTHETIC_NONFLASH"),
		textNode("year", "OFFLINE"),
		textNode("market", "SYNTHETIC"),
		textNode("make", "gc8tune"),
		textNode("model", "AE481 engineering-value workspace - DO NOT FLASH"),
		textNode("submodel", "NONFLASH "+b.manifest.Summary.CalibrationID),
		textNode("transmission", "Offline editor only"),
		textNode("memmodel", "GC8TUNE_SYNTHETIC_NONFLASH", "endian", "big"),
		textNode("flashmethod", "GC8TUNE_NONFLASH_UNSUPPORTED"),
		textNode("filesize", strconv.Itoa(WorkspaceSize)),
	}
	return n
}

func address(at int) string { return fmt.Sprintf("%X", at) }

func decimalPlaces(b *bundle, m MapLayout) int {
	// The external display uses the largest precision in this map. Import
	// still applies each cell's individual source precision.
	n := 0
	tm := b.source.Map(m.MapID)
	for r := 0; r < tm.Rows(); r++ {
		for c := 0; c < tm.Cols(); c++ {
			if d := tm.Decimals(r, c); d > n {
				n = d
			}
		}
	}
	return n
}

func rrFormat(dec int) string {
	if dec == 0 {
		return "0"
	}
	return "0." + strings.Repeat("0", dec)
}

func increment(dec int) string {
	if dec == 0 {
		return "1"
	}
	return "0." + strings.Repeat("0", dec-1) + "1"
}

func rrScaling(units string, dec int) xmlNode {
	return node("scaling", "units", units, "expression", "x", "to_byte", "x", "format", rrFormat(dec), "fineincrement", increment(dec), "coarseincrement", "1")
}

func mapDescription(m MapLayout) string {
	text := workspaceWarning + ". Map ID: " + m.MapID + ". Values are synthetic float32 engineering values with identity scaling. Import rounds each edited cell to its original token precision and reports every accepted edit. Native ECU encoding is not represented."
	if d := defs.AE481().Map(m.MapID); d != nil && d.Desc != "" {
		text += "\n\n" + d.Desc
	}
	for _, a := range []*AxisLayout{m.XAxis, m.YAxis} {
		if a == nil {
			continue
		}
		if a.Ordinal {
			text += "\n\n" + a.Name + ": these numbers are ordinal positions, not measured physical breakpoints."
		}
		if len(a.Labels) != 0 {
			var labels []string
			for i, label := range a.Labels {
				labels = append(labels, strconv.Itoa(i+1)+"="+label)
			}
			text += "\n" + strings.Join(labels, "; ")
		}
		if !a.Editable {
			text += "\nThis axis is immutable on import."
		}
	}
	return text
}

func tableType(m MapLayout) string {
	if m.Rows > 1 && m.Columns > 1 {
		return "3D"
	}
	if m.Rows > 1 || m.Columns > 1 {
		return "2D"
	}
	return "1D"
}

func romraiderXML(b *bundle) ([]byte, error) {
	root, rom := node("roms"), node("rom")
	rom.children = append(rom.children, romIdentity(b))
	for _, m := range b.manifest.Maps {
		if !m.Editable {
			continue
		}
		attrs := []string{"name", m.Name + " [" + m.MapID + "]", "category", "NONFLASH / " + m.Category, "type", tableType(m), "storageaddress", address(m.Offset), "storagetype", "float", "endian", "big", "swapxy", "false", "userlevel", "1"}
		// RomRaider's 2D parser uses sizey when present. A one-row vector
		// must therefore carry only sizex, rather than an overriding sizey=1.
		if m.Rows == 1 && m.Columns > 1 {
			attrs = append(attrs, "sizex", strconv.Itoa(m.Columns))
		} else if m.Rows > 1 && m.Columns == 1 {
			attrs = append(attrs, "sizey", strconv.Itoa(m.Rows))
		} else {
			attrs = append(attrs, "sizex", strconv.Itoa(m.Columns), "sizey", strconv.Itoa(m.Rows))
		}
		table := node("table", attrs...)
		table.children = append(table.children, rrScaling(m.Units, decimalPlaces(b, m)))
		for _, axis := range []struct {
			layout *AxisLayout
			kind   string
			dim    string
		}{{m.XAxis, "X Axis", "sizex"}, {m.YAxis, "Y Axis", "sizey"}} {
			if axis.layout == nil {
				continue
			}
			a := axis.layout
			ax := node("table", "name", a.Name, "type", axis.kind, "storageaddress", address(a.Offset), "storagetype", "float", "endian", "big", axis.dim, strconv.Itoa(a.Count))
			ax.children = append(ax.children, rrScaling(a.Units, axisDecimals(b, a)))
			table.children = append(table.children, ax)
		}
		table.children = append(table.children, textNode("description", mapDescription(m)))
		rom.children = append(rom.children, table)
	}
	root.children = append(root.children, rom)
	return encodeXML(root)
}

func axisDecimals(b *bundle, a *AxisLayout) int {
	if a.Ordinal {
		return 0
	}
	if a.MapID != "" {
		if tm := b.source.Map(a.MapID); tm != nil {
			n := 0
			for c := 0; c < tm.Cols(); c++ {
				if tm.Decimals(0, c) > n {
					n = tm.Decimals(0, c)
				}
			}
			return n
		}
	}
	// Fixed numeric definitions use up to four decimal places; keeping six
	// avoids presenting an ordinal-looking rounded physical scale.
	return 6
}

func efScaling(name, units string, dec int) xmlNode {
	return node("scaling", "name", name, "units", units, "toexpr", "x", "frexpr", "x", "format", "%0."+strconv.Itoa(dec)+"f", "min", "-3.4028234e38", "max", "3.4028234e38", "inc", increment(dec), "storagetype", "float", "endian", "big")
}

func ecuflashXML(b *bundle) ([]byte, error) {
	root := node("rom")
	root.children = append(root.children, romIdentity(b))
	var tables []xmlNode
	for i, m := range b.manifest.Maps {
		if !m.Editable {
			continue
		}
		scaling := "gc8tune_map_" + strconv.Itoa(i)
		root.children = append(root.children, efScaling(scaling, m.Units, decimalPlaces(b, m)))
		attrs := []string{"name", m.Name + " [" + m.MapID + "]", "category", "NONFLASH / " + m.Category, "type", tableType(m), "address", address(m.Offset), "scaling", scaling, "level", "1"}
		if m.Rows > 1 && m.Columns > 1 {
			attrs = append(attrs, "sizex", strconv.Itoa(m.Columns), "sizey", strconv.Itoa(m.Rows))
		} else if m.Rows > 1 {
			attrs = append(attrs, "elements", strconv.Itoa(m.Rows))
		} else {
			attrs = append(attrs, "elements", strconv.Itoa(m.Columns))
		}
		table := node("table", attrs...)
		for j, axis := range []struct {
			layout *AxisLayout
			kind   string
		}{{m.XAxis, "X Axis"}, {m.YAxis, "Y Axis"}} {
			if axis.layout == nil {
				continue
			}
			a := axis.layout
			axisScaling := scaling + "_axis_" + strconv.Itoa(j)
			root.children = append(root.children, efScaling(axisScaling, a.Units, axisDecimals(b, a)))
			table.children = append(table.children, node("table", "name", a.Name, "type", axis.kind, "address", address(a.Offset), "elements", strconv.Itoa(a.Count), "scaling", axisScaling))
		}
		table.children = append(table.children, textNode("description", mapDescription(m)))
		tables = append(tables, table)
	}
	root.children = append(root.children, tables...)
	return encodeXML(root)
}
