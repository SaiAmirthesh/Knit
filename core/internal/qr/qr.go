package qr

import (
	"fmt"
	"strings"
)

// Minimal pure-Go QR Code generator (ISO/IEC 18004) supporting Byte mode,
// Error Correction Level L, Versions 1–6 (up to 134 bytes).

type versionSpec struct {
	version   int
	size      int
	dataBytes int // total data codewords across all blocks
	ecPerBlk  int // EC codewords per block
	numBlocks int
	align     []int
	remBits   int
}

var versions = []versionSpec{
	{version: 1, size: 21, dataBytes: 19, ecPerBlk: 7, numBlocks: 1, align: nil, remBits: 0},
	{version: 2, size: 25, dataBytes: 34, ecPerBlk: 10, numBlocks: 1, align: []int{6, 18}, remBits: 7},
	{version: 3, size: 29, dataBytes: 55, ecPerBlk: 15, numBlocks: 1, align: []int{6, 22}, remBits: 7},
	{version: 4, size: 33, dataBytes: 80, ecPerBlk: 20, numBlocks: 1, align: []int{6, 26}, remBits: 7},
	{version: 5, size: 37, dataBytes: 108, ecPerBlk: 26, numBlocks: 1, align: []int{6, 30}, remBits: 7},
	{version: 6, size: 41, dataBytes: 136, ecPerBlk: 18, numBlocks: 2, align: []int{6, 34}, remBits: 7},
}

// Matrix represents an encoded QR code (true = dark module).
type Matrix struct {
	Size    int
	Modules [][]bool
}

// Encode encodes text as a QR Code (Byte mode, EC level L, Versions 1–6).
func Encode(text string) (*Matrix, error) {
	data := []byte(text)
	var spec versionSpec
	found := false
	for _, v := range versions {
		// Byte mode uses 4-bit mode + 8-bit length (12 bits) for Versions 1–9.
		maxBytes := (v.dataBytes*8 - 12) / 8
		if len(data) <= maxBytes {
			spec = v
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("qr: input too long (%d bytes; max 134)", len(data))
	}

	codewords := buildDataCodewords(data, spec)
	finalBytes := appendErrorCorrectionAndInterleave(codewords, spec)
	bits := bytesToBits(finalBytes, spec.remBits)

	base := newGrid(spec.size)
	isFunc := newGrid(spec.size)

	placeFinder(base, isFunc, 0, 0)
	placeFinder(base, isFunc, spec.size-7, 0)
	placeFinder(base, isFunc, 0, spec.size-7)
	placeTiming(base, isFunc)
	placeAlignment(base, isFunc, spec.align)
	reserveFormatInfo(base, isFunc, spec.size)

	placeData(base, isFunc, bits)

	bestMask := 0
	bestScore := int(^uint(0) >> 1)
	var best [][]bool
	for mask := 0; mask < 8; mask++ {
		m := cloneGrid(base)
		applyMask(m, isFunc, mask)
		writeFormatInfo(m, formatBitsL(mask))
		score := penaltyScore(m)
		if score < bestScore {
			bestScore = score
			bestMask = mask
			best = m
		}
	}
	_ = bestMask
	return &Matrix{Size: spec.size, Modules: best}, nil
}

// RenderTerminal renders the QR code using compact UTF-8 half-block characters
// with a 2-module white quiet zone (dark-on-light so phone cameras scan reliably).
func RenderTerminal(text string) (string, error) {
	m, err := Encode(text)
	if err != nil {
		return "", err
	}
	return m.RenderTerminal(), nil
}

// RenderSVG encodes text and returns a self-contained SVG QR code with a white quiet zone.
func RenderSVG(text string) (string, error) {
	m, err := Encode(text)
	if err != nil {
		return "", err
	}
	return m.RenderSVG(), nil
}

// RenderSVG renders m as a crisp, scalable SVG QR code with a 2-module white quiet zone.
func (m *Matrix) RenderSVG() string {
	const quiet = 2
	total := m.Size + quiet*2
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, total, total)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/>`, total, total)
	b.WriteString(`<path fill="#070807" d="`)
	for r := 0; r < m.Size; r++ {
		for c := 0; c < m.Size; c++ {
			if m.Modules[r][c] {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", c+quiet, r+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}

// RenderTerminal renders m as compact UTF-8 half-blocks with a quiet zone.
func (m *Matrix) RenderTerminal() string {
	const quiet = 2
	total := m.Size + quiet*2
	isDark := func(r, c int) bool {
		mr, mc := r-quiet, c-quiet
		if mr < 0 || mc < 0 || mr >= m.Size || mc >= m.Size {
			return false
		}
		return m.Modules[mr][mc]
	}

	var b strings.Builder
	// Render dark modules as dark foreground/empty on inverted terminal?
	// Using light background characters (█ = light, ' ' = dark) guarantees high contrast
	// on standard dark terminals so phone cameras scan immediately.
	for r := 0; r < total; r += 2 {
		for c := 0; c < total; c++ {
			topLight := !isDark(r, c)
			botLight := true
			if r+1 < total {
				botLight = !isDark(r+1, c)
			}
			switch {
			case topLight && botLight:
				b.WriteRune('█')
			case topLight && !botLight:
				b.WriteRune('▀')
			case !topLight && botLight:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func buildDataCodewords(data []byte, spec versionSpec) []byte {
	var bits []bool
	pushBits := func(val, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, ((val>>i)&1) == 1)
		}
	}

	// Byte mode indicator (0100) + 8-bit character count.
	pushBits(0b0100, 4)
	pushBits(len(data), 8)
	for _, byt := range data {
		pushBits(int(byt), 8)
	}

	totalBits := spec.dataBytes * 8
	// Up to 4 terminator zero bits.
	for i := 0; i < 4 && len(bits) < totalBits; i++ {
		bits = append(bits, false)
	}
	// Pad to byte boundary.
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}

	out := make([]byte, 0, spec.dataBytes)
	for i := 0; i < len(bits); i += 8 {
		var byt byte
		for j := 0; j < 8; j++ {
			if bits[i+j] {
				byt |= 1 << (7 - j)
			}
		}
		out = append(out, byt)
	}

	pad := [2]byte{0xEC, 0x11}
	for i := 0; len(out) < spec.dataBytes; i++ {
		out = append(out, pad[i%2])
	}
	return out
}

func appendErrorCorrectionAndInterleave(data []byte, spec versionSpec) []byte {
	blkLen := spec.dataBytes / spec.numBlocks
	dataBlocks := make([][]byte, spec.numBlocks)
	ecBlocks := make([][]byte, spec.numBlocks)
	gen := rsGenerator(spec.ecPerBlk)

	for i := 0; i < spec.numBlocks; i++ {
		blk := data[i*blkLen : (i+1)*blkLen]
		dataBlocks[i] = blk
		ecBlocks[i] = rsRemainder(blk, gen)
	}

	out := make([]byte, 0, spec.dataBytes+spec.numBlocks*spec.ecPerBlk)
	for i := 0; i < blkLen; i++ {
		for b := 0; b < spec.numBlocks; b++ {
			out = append(out, dataBlocks[b][i])
		}
	}
	for i := 0; i < spec.ecPerBlk; i++ {
		for b := 0; b < spec.numBlocks; b++ {
			out = append(out, ecBlocks[b][i])
		}
	}
	return out
}

func bytesToBits(data []byte, remBits int) []bool {
	out := make([]bool, 0, len(data)*8+remBits)
	for _, byt := range data {
		for i := 7; i >= 0; i-- {
			out = append(out, ((byt>>i)&1) == 1)
		}
	}
	for i := 0; i < remBits; i++ {
		out = append(out, false)
	}
	return out
}

// GF(256) arithmetic with QR primitive polynomial 0x11D.
func gfMul(x, y byte) byte {
	var z byte
	for i := 7; i >= 0; i-- {
		hi := z & 0x80
		z <<= 1
		if hi != 0 {
			z ^= 0x1D
		}
		if (y>>i)&1 != 0 {
			z ^= x
		}
	}
	return z
}

func rsGenerator(degree int) []byte {
	res := make([]byte, degree)
	res[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := 0; j < degree; j++ {
			res[j] = gfMul(res[j], root)
			if j+1 < degree {
				res[j] ^= res[j+1]
			}
		}
		root = gfMul(root, 2)
	}
	return res
}

func rsRemainder(data, gen []byte) []byte {
	rem := make([]byte, len(gen))
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[len(rem)-1] = 0
		for i, c := range gen {
			rem[i] ^= gfMul(c, factor)
		}
	}
	return rem
}

func newGrid(size int) [][]bool {
	g := make([][]bool, size)
	for i := range g {
		g[i] = make([]bool, size)
	}
	return g
}

func cloneGrid(src [][]bool) [][]bool {
	dst := make([][]bool, len(src))
	for i := range src {
		dst[i] = make([]bool, len(src[i]))
		copy(dst[i], src[i])
	}
	return dst
}

func setFunc(m, isFunc [][]bool, r, c int, dark bool) {
	if r < 0 || c < 0 || r >= len(m) || c >= len(m) {
		return
	}
	m[r][c] = dark
	isFunc[r][c] = true
}

func placeFinder(m, isFunc [][]bool, top, left int) {
	for dr := -1; dr <= 7; dr++ {
		for dc := -1; dc <= 7; dc++ {
			r, c := top+dr, left+dc
			if r < 0 || c < 0 || r >= len(m) || c >= len(m) {
				continue
			}
			inOuter := dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6
			inBorder := dr == 0 || dr == 6 || dc == 0 || dc == 6
			inCenter := dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4
			setFunc(m, isFunc, r, c, inOuter && (inBorder || inCenter))
		}
	}
}

func placeTiming(m, isFunc [][]bool) {
	size := len(m)
	for i := 8; i < size-8; i++ {
		dark := i%2 == 0
		if !isFunc[6][i] {
			setFunc(m, isFunc, 6, i, dark)
		}
		if !isFunc[i][6] {
			setFunc(m, isFunc, i, 6, dark)
		}
	}
}

func placeAlignment(m, isFunc [][]bool, coords []int) {
	for _, r0 := range coords {
		for _, c0 := range coords {
			// Skip finder corners.
			if isFunc[r0][c0] {
				continue
			}
			for dr := -2; dr <= 2; dr++ {
				for dc := -2; dc <= 2; dc++ {
					dark := dr == -2 || dr == 2 || dc == -2 || dc == 2 || (dr == 0 && dc == 0)
					setFunc(m, isFunc, r0+dr, c0+dc, dark)
				}
			}
		}
	}
}

func reserveFormatInfo(m, isFunc [][]bool, size int) {
	for i := 0; i <= 8; i++ {
		if i != 6 {
			setFunc(m, isFunc, 8, i, false)
			setFunc(m, isFunc, i, 8, false)
		}
	}
	for i := 0; i < 8; i++ {
		setFunc(m, isFunc, 8, size-1-i, false)
		setFunc(m, isFunc, size-1-i, 8, false)
	}
	// Mandatory dark module.
	setFunc(m, isFunc, size-8, 8, true)
}

func placeData(m, isFunc [][]bool, bits []bool) {
	size := len(m)
	idx := 0
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		upward := ((right + 1) & 2) == 0
		for v := 0; v < size; v++ {
			r := v
			if upward {
				r = size - 1 - v
			}
			for dx := 0; dx < 2; dx++ {
				c := right - dx
				if !isFunc[r][c] && idx < len(bits) {
					m[r][c] = bits[idx]
					idx++
				}
			}
		}
	}
}

func applyMask(m, isFunc [][]bool, mask int) {
	size := len(m)
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if isFunc[r][c] {
				continue
			}
			var invert bool
			switch mask {
			case 0:
				invert = (r+c)%2 == 0
			case 1:
				invert = r%2 == 0
			case 2:
				invert = c%3 == 0
			case 3:
				invert = (r+c)%3 == 0
			case 4:
				invert = (r/2+c/3)%2 == 0
			case 5:
				invert = (r*c)%2+(r*c)%3 == 0
			case 6:
				invert = ((r*c)%2+(r*c)%3)%2 == 0
			case 7:
				invert = ((r+c)%2+(r*c)%3)%2 == 0
			}
			if invert {
				m[r][c] = !m[r][c]
			}
		}
	}
}

// formatBitsL computes the 15-bit BCH(15,5) format word for EC Level L (01) and mask 0..7.
func formatBitsL(mask int) int {
	data := (0b01 << 3) | (mask & 7)
	rem := data << 10
	for i := 4; i >= 0; i-- {
		if (rem & (1 << (i + 10))) != 0 {
			rem ^= 0x537 << i
		}
	}
	return ((data << 10) | rem) ^ 0x5412
}

func writeFormatInfo(m [][]bool, bits int) {
	size := len(m)
	bit := func(i int) bool { return ((bits >> i) & 1) == 1 }

	// Copy 1 around top-left finder (bits 14..0).
	for i := 0; i <= 5; i++ {
		m[8][i] = bit(14 - i)
	}
	m[8][7] = bit(8)
	m[8][8] = bit(7)
	m[7][8] = bit(6)
	for i := 0; i <= 5; i++ {
		m[5-i][8] = bit(5 - i)
	}

	// Copy 2 along bottom-left (bits 14..8) and top-right (bits 7..0).
	for i := 0; i < 7; i++ {
		m[size-1-i][8] = bit(14 - i)
	}
	for i := 0; i < 8; i++ {
		m[8][size-8+i] = bit(7 - i)
	}
	// Mandatory dark module.
	m[size-8][8] = true
}

func penaltyScore(m [][]bool) int {
	size := len(m)
	score := 0

	// N1: runs of 5+ same-color modules in rows and columns.
	for r := 0; r < size; r++ {
		runColor, runLen := m[r][0], 1
		for c := 1; c < size; c++ {
			if m[r][c] == runColor {
				runLen++
			} else {
				if runLen >= 5 {
					score += 3 + (runLen - 5)
				}
				runColor, runLen = m[r][c], 1
			}
		}
		if runLen >= 5 {
			score += 3 + (runLen - 5)
		}
	}
	for c := 0; c < size; c++ {
		runColor, runLen := m[0][c], 1
		for r := 1; r < size; r++ {
			if m[r][c] == runColor {
				runLen++
			} else {
				if runLen >= 5 {
					score += 3 + (runLen - 5)
				}
				runColor, runLen = m[r][c], 1
			}
		}
		if runLen >= 5 {
			score += 3 + (runLen - 5)
		}
	}

	// N2: 2x2 same-color blocks.
	for r := 0; r < size-1; r++ {
		for c := 0; c < size-1; c++ {
			v := m[r][c]
			if m[r][c+1] == v && m[r+1][c] == v && m[r+1][c+1] == v {
				score += 3
			}
		}
	}

	// N4: dark module balance around 50%.
	dark := 0
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if m[r][c] {
				dark++
			}
		}
	}
	total := size * size
	k := (abs(dark*20-total*10) + total - 1) / total
	score += k * 10
	return score
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
