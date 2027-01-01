package core

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"html"
	"strconv"
	"strings"
)

type danmakuItem struct {
	time  float64
	mode  int
	size  int
	color int
	text  string
}

// parseDanmakuXML extracts <d p="time,mode,size,color,...">text</d> entries.
func parseDanmakuXML(data []byte) []danmakuItem {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var out []danmakuItem
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "d" {
			continue
		}
		var p string
		for _, a := range start.Attr {
			if a.Name.Local == "p" {
				p = a.Value
				break
			}
		}
		fields := strings.Split(p, ",")
		if len(fields) < 4 {
			continue
		}
		sec, err := strconv.ParseFloat(strings.TrimSpace(fields[0]), 64)
		if err != nil || sec < 0 {
			continue
		}
		mode, _ := strconv.Atoi(fields[1])
		size, _ := strconv.Atoi(fields[2])
		color, _ := strconv.Atoi(fields[3])
		if size <= 0 {
			size = 25
		}
		var text string
		if err := dec.DecodeElement(&text, &start); err != nil {
			continue
		}
		text = strings.TrimSpace(html.UnescapeString(text))
		if text == "" {
			continue
		}
		out = append(out, danmakuItem{time: sec, mode: mode, size: size, color: color, text: text})
	}
	return out
}

func assTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	cs := int(sec*100 + 0.5)
	h := cs / 360000
	cs %= 360000
	m := cs / 6000
	cs %= 6000
	s := cs / 100
	cs %= 100
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, cs)
}

func assColor(dec int) string {
	r := (dec >> 16) & 0xff
	g := (dec >> 8) & 0xff
	b := dec & 0xff
	return fmt.Sprintf("&H%02X%02X%02X&", b, g, r)
}

func assEscape(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "{", "｛")
	s = strings.ReplaceAll(s, "}", "｝")
	return s
}

// danmakuXMLToASS converts Bilibili danmaku XML to a minimal ASS subtitle file.
// Scrolling (mode 1-3) and top/bottom (mode 4/5) comments are rendered; other
// modes are skipped. Colors and sizes are preserved.
func danmakuXMLToASS(data []byte) []byte {
	items := parseDanmakuXML(data)
	var sb strings.Builder
	sb.WriteString("[Script Info]\n")
	sb.WriteString("Title: bili-dl danmaku\n")
	sb.WriteString("ScriptType: v4.00+\n")
	sb.WriteString("PlayResX: 1920\n")
	sb.WriteString("PlayResY: 1080\n")
	sb.WriteString("WrapStyle: 2\n")
	sb.WriteString("ScaledBorderAndShadow: yes\n\n")
	sb.WriteString("[V4+ Styles]\n")
	sb.WriteString("Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	sb.WriteString("Style: Danmaku,Microsoft YaHei,36,&H00FFFFFF,&H00FFFFFF,&H00000000,&H64000000,0,0,0,0,100,100,0,0,1,2,0,7,0,0,0,1\n\n")
	sb.WriteString("[Events]\n")
	sb.WriteString("Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	for _, d := range items {
		text := assEscape(d.text)
		if text == "" {
			continue
		}
		size := d.size
		if size < 12 {
			size = 12
		}
		if size > 96 {
			size = 96
		}
		colorTag := fmt.Sprintf("{\\fs%d\\c%s}", size, assColor(d.color))
		start := d.time
		dur := 3.5
		switch d.mode {
		case 1, 2, 3: // scroll
			sb.WriteString(fmt.Sprintf("Dialogue: 0,%s,%s,Danmaku,,0,0,0,,{\\move(1920,80,0,120)}%s%s\n", assTime(start), assTime(start+dur), colorTag, text))
		case 4: // bottom
			sb.WriteString(fmt.Sprintf("Dialogue: 0,%s,%s,Danmaku,,0,0,0,,{\\an2\\pos(960,1020)}%s%s\n", assTime(start), assTime(start+dur), colorTag, text))
		case 5: // top
			sb.WriteString(fmt.Sprintf("Dialogue: 0,%s,%s,Danmaku,,0,0,0,,{\\an8\\pos(960,60)}%s%s\n", assTime(start), assTime(start+dur), colorTag, text))
		}
	}
	return []byte(sb.String())
}
