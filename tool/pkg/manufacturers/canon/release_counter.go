package canon

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/DigitalN/Open-Shutter-Count/tool/pkg/manufacturers"
	"github.com/DigitalN/Open-Shutter-Count/tool/pkg/ptp"
)

// MethodEventChannel is property 0xD167 on Canon's event channel, which
// bodies like the EOS R8 answer in steps of 1,000.
const MethodEventChannel = "canon-event-channel-0xd167"

// releaseCounterLen is 0xD167's size: four 32 bit words.
const releaseCounterLen = 16

// releaseCounterStep is what 0xD167 counts in. Each word is a count rounded
// up to a multiple of it.
const releaseCounterStep = 1000

// counterLayout is which of 0xD167's words, numbered from 1, holds which count.
type counterLayout struct {
	Mechanical, All int
}

// r8Layout is how the EOS R8 lays 0xD167 out, and how any body not known to
// differ is read.
var r8Layout = counterLayout{Mechanical: 3, All: 4}

// otherLayouts are the bodies known to lay 0xD167 out some other way, by the
// name they report.
//
// The EOS 90D has the two counts the other way round (issue 42, firmware
// 1.1.1): 16, 1, 8000, 7000. Every photo can't be fewer than the mechanical
// ones, and another shutter count app gave that camera's count as 7,000 or
// less. That isn't proof of what word 3 counts, so its reading says not fully
// tested until the tested list has it.
var otherLayouts = map[string]counterLayout{
	"EOS 90D": {Mechanical: 4, All: 3},
}

// layoutFor is how the body that calls itself model lays 0xD167 out.
func layoutFor(model string) counterLayout {
	if layout, ok := otherLayouts[model]; ok {
		return layout
	}

	return r8Layout
}

// eventModel is a body read on the event channel, named by its USB product ID.
type eventModel struct {
	Name      string
	ProductID uint16
}

// eventModels names bodies read on the event channel by their USB product ID,
// for the device list and `models`. Every body that lists the event channel is
// sent the same commands, and read the R8's way unless otherLayouts has it;
// whether its reading says tested is up to the tested list (tested.json).
//
// On the EOS R8 (2026-11-04, firmware 1.5.0, docs/R8-PROGRESS.md): word 4 is
// every photo, electronic included, rounded up to a thousand. It read 22000
// with a photo's own total at 21,270, and no single-shutter count fits that
// sum. Word 3 is the mechanical shutter: it stepped from 1000 to 2000 across
// 20 Elec. 1st-curtain and 7 Electronic photos, and the only alternative,
// electronic, would put around 20,000 photos on a shutter the owner has barely
// used.
var eventModels = []eventModel{
	{Name: "EOS R8", ProductID: 0x330c},
}

// ReleaseCounter is 0xD167 decoded: each count is given to within a range,
// because the camera rounds it up to a thousand.
type ReleaseCounter struct {
	Mechanical Range
	All        Range
	Electronic Range
}

// Range is a count known to be from Min to Max.
type Range struct {
	Min, Max uint32
}

// DecodeReleaseCounter reads 0xD167: 16, 1, then the mechanical count and every
// photo, in the order layout gives, each rounded up to a thousand. Anything
// else is refused rather than read some other way, including counts that only
// make sense in the other order.
func DecodeReleaseCounter(raw []byte, layout counterLayout) (ReleaseCounter, error) {
	if len(raw) != releaseCounterLen {
		return ReleaseCounter{}, fmt.Errorf("0xd167 is %d bytes, not %d: %s", len(raw), releaseCounterLen, hex.EncodeToString(raw))
	}

	word := func(n int) uint32 { return binary.LittleEndian.Uint32(raw[4*(n-1):]) }

	if word(1) != releaseCounterLen || word(2) != 1 {
		return ReleaseCounter{}, fmt.Errorf("0xd167 doesn't start 16, 1: %s", hex.EncodeToString(raw))
	}

	mechanical, all := word(layout.Mechanical), word(layout.All)

	if mechanical%releaseCounterStep != 0 || all%releaseCounterStep != 0 || mechanical > all {
		return ReleaseCounter{}, fmt.Errorf(
			"0xd167 words 3 and 4 aren't multiples of 1,000 with word %d, every photo, the larger: %d, %d",
			layout.All, word(3), word(4))
	}

	out := ReleaseCounter{Mechanical: roundedUp(mechanical), All: roundedUp(all)}

	// Electronic is every photo less the mechanical ones.
	out.Electronic.Max = out.All.Max - out.Mechanical.Min
	if out.All.Min > out.Mechanical.Max {
		out.Electronic.Min = out.All.Min - out.Mechanical.Max
	}

	return out, nil
}

// roundedUp is the range a count rounded up to a thousand came from.
func roundedUp(v uint32) Range {
	if v == 0 {
		return Range{}
	}

	return Range{Min: v - releaseCounterStep + 1, Max: v}
}

// errNoReleaseCounter means the camera's event channel didn't include 0xD167.
var errNoReleaseCounter = errors.New("the camera didn't report property 0xd167")

const releaseCounterNote = `  The camera keeps these counts in thousands, rounded up, so it can only say
  which thousand each is in. A photo's own metadata holds the exact total.`

// readReleaseCounter reads 0xD167 off the event channel. On a body the tested
// list doesn't have with this method, a camera that doesn't report 0xD167 in
// the layout expected of it is one that can't be read yet.
func (r *Reader) readReleaseCounter(device *ptp.Device, camera ptp.DeviceInfo, reading *manufacturers.Reading) error {
	isTested := r.tested.Has(reading.Model, MethodEventChannel)

	table, err := ReadEventTable(device, camera, r.logger)
	reading.Steps = append(reading.Steps, table.Steps...)

	if errors.Is(err, ErrNoEventChannel) {
		return r.notYet(reading.Model, MethodEventChannel, err)
	}

	if err != nil {
		return fmt.Errorf("reading the event channel: %w", err)
	}

	// The serial number is kept for the app's result screen. The steps only
	// say whether it came, since they go in the log.
	reading.SerialNumber = table.SerialNumber()
	if reading.SerialNumber != "" {
		reading.Steps = append(reading.Steps, "0xd1af (serial number): reported")
	} else {
		reading.Steps = append(reading.Steps, "0xd1af (serial number): not reported")
	}

	raw, ok := table.Property(PropShutterReleaseCounter)
	if !ok {
		return r.notYet(reading.Model, MethodEventChannel, errNoReleaseCounter)
	}

	reading.Steps = append(reading.Steps, "0xd167: "+hex.EncodeToString(raw))

	layout := layoutFor(reading.Model)
	if layout != r8Layout {
		reading.Steps = append(reading.Steps, fmt.Sprintf(
			"read the %s's way: word %d as every photo, word %d as the mechanical shutter",
			reading.Model, layout.All, layout.Mechanical))
	}

	counts, err := DecodeReleaseCounter(raw, layout)
	if err != nil {
		return r.notYet(reading.Model, MethodEventChannel, err)
	}

	counter := func(label, location string, rng Range) manufacturers.Counter {
		return manufacturers.Counter{
			Label: label, Location: location, Range: true, Min: rng.Min, Value: rng.Max, Raw: raw,
		}
	}

	reading.Confirmed = isTested
	reading.Method = MethodEventChannel
	reading.Note = releaseCounterNote
	reading.Counters = []manufacturers.Counter{
		counter("Mechanical shutter", fmt.Sprintf("0xd167 word %d", layout.Mechanical), counts.Mechanical),
		counter("Electronic shutter", fmt.Sprintf("word %d less word %d", layout.All, layout.Mechanical), counts.Electronic),
		counter("All photos", fmt.Sprintf("0xd167 word %d", layout.All), counts.All),
	}

	return nil
}
