package canon

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// r8D167 is what the maintainer's EOS R8 reported after the 2026-11-04 test.
var r8D167 = []byte{
	0x10, 0, 0, 0, 0x01, 0, 0, 0, 0xd0, 0x07, 0, 0, 0xf0, 0x55, 0, 0,
}

// d90D167 is what the EOS 90D in issue 42 reported (firmware 1.1.1): 16, 1,
// 8000, 7000.
var d90D167 = []byte{
	0x10, 0, 0, 0, 0x01, 0, 0, 0, 0x40, 0x1f, 0, 0, 0x58, 0x1b, 0, 0,
}

func TestDecodeReleaseCounter(t *testing.T) {
	counts, err := DecodeReleaseCounter(r8D167, layoutFor("EOS R8"))
	require.NoError(t, err)

	assert.Equal(t, ReleaseCounter{
		Mechanical: Range{Min: 1001, Max: 2000},
		All:        Range{Min: 21001, Max: 22000},
		Electronic: Range{Min: 19001, Max: 20999},
	}, counts)
}

func TestDecodeReleaseCounterOn90D(t *testing.T) {
	counts, err := DecodeReleaseCounter(d90D167, layoutFor("EOS 90D"))
	require.NoError(t, err)

	assert.Equal(t, ReleaseCounter{
		Mechanical: Range{Min: 6001, Max: 7000},
		All:        Range{Min: 7001, Max: 8000},
		Electronic: Range{Min: 1, Max: 1999},
	}, counts)
}

// Only the 90D is known to have its counts the other way round. A body that
// isn't known to and does is refused, and so is a 90D that has them the R8's
// way round: either means the layout isn't understood.
func TestDecodeReleaseCounterRefusesTheOtherOrder(t *testing.T) {
	for _, model := range []string{"EOS R8", "EOS 850D", "EOS 250D", "EOS M6 Mark II", "Canon camera (USB 04a9:32ea)"} {
		_, err := DecodeReleaseCounter(d90D167, layoutFor(model))
		require.ErrorContains(t, err, "8000, 7000", model)
	}

	_, err := DecodeReleaseCounter(r8D167, layoutFor("EOS 90D"))
	require.ErrorContains(t, err, "2000, 22000")
}

func TestDecodeReleaseCounterNewCamera(t *testing.T) {
	// libgphoto2's M50 Mark II dump: 1000 and 1000.
	counts, err := DecodeReleaseCounter([]byte{
		0x10, 0, 0, 0, 0x01, 0, 0, 0, 0xe8, 0x03, 0, 0, 0xe8, 0x03, 0, 0,
	}, layoutFor("EOS M50m2"))
	require.NoError(t, err)

	assert.Equal(t, Range{Min: 1, Max: 1000}, counts.Mechanical)
	assert.Equal(t, Range{Min: 0, Max: 999}, counts.Electronic)
}

func TestDecodeReleaseCounterRefusesOtherLayouts(t *testing.T) {
	for name, raw := range map[string][]byte{
		"short":               r8D167[:12],
		"other header":        append([]byte{0x10, 0, 0, 0, 0x02, 0, 0, 0}, r8D167[8:]...),
		"not thousands":       {0x10, 0, 0, 0, 0x01, 0, 0, 0, 0xd1, 0x07, 0, 0, 0xf0, 0x55, 0, 0},
		"mechanical over all": {0x10, 0, 0, 0, 0x01, 0, 0, 0, 0xf0, 0x55, 0, 0, 0xd0, 0x07, 0, 0},
	} {
		_, err := DecodeReleaseCounter(raw, layoutFor("EOS R8"))
		assert.Error(t, err, name)
	}
}
