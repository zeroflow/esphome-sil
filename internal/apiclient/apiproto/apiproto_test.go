package apiproto

import (
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"
)

// The golden bytes were generated inside the pinned image
// (ghcr.io/esphome/esphome:2026.10.1) with aioesphomeapi's protobuf code
// (docker run --rm --pull=never --network none, the image's python3), key
// 0x12345678 unless the message has none.
type golden struct {
	name string
	got  []byte
	want string // hex
}

func goldens(t *testing.T) []golden {
	t.Helper()
	entity := func(kind string, key uint32, obj, name string) []byte {
		_, b, err := EncodeListEntity(kind, key, obj, name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	return []golden{
		// The six strings of the plan's must-have truth.
		{"NumberCommand 0.5", EncodeNumberCommand(0x12345678, 0.5), "0d78563412150000003f"},
		{"ButtonCommand", EncodeButtonCommand(0x12345678), "0d78563412"},
		{"TextCommand", EncodeTextCommand(0x12345678, "Q,1,0.5,6000"), "0d78563412120c512c312c302e352c36303030"},
		{"TextSensorState", EncodeTextSensorState(0x12345678, "abc", false), "0d785634121203616263"},
		{"SensorState 1234.0", EncodeSensorState(0x12345678, 1234, false), "0d785634121500409a44"},
		{"SubscribeStatesRequest is empty", nil, ""},

		{"HelloRequest", EncodeHelloRequest("sil", 1, 10), "0a0373696c1001180a"},
		{"HelloResponse", EncodeHelloResponse(1, 19, "2026.10.1", "sil-a"), "080110131a09323032362e31302e31220573696c2d61"},
		{"ListEntitiesText", entity("text", 0x12345678, "meter_command", "Meter Command"),
			"0a0d6d657465725f636f6d6d616e6415785634121a0d4d6574657220436f6d6d616e64"},
		{"ListEntitiesTextSensor", entity("text_sensor", 0x12345678, "meter_info", "Meter Info"),
			"0a0a6d657465725f696e666f15785634121a0a4d6574657220496e666f"},
		{"ListEntitiesSensor", entity("sensor", 0x12345678, "rpm", "RPM"), "0a0372706d15785634121a0352504d"},
		{"ListEntitiesButton", entity("button", 0x12345678, "b", "B"), "0a016215785634121a0142"},
		{"ListEntitiesNumber", entity("number", 0x12345678, "n", "N"), "0a016e15785634121a014e"},
		{"ListEntitiesSwitch", entity("switch", 0x12345678, "s", "S"), "0a017315785634121a0153"},
		{"DeviceInfoResponse", EncodeDeviceInfo(DeviceInfo{
			Name: "sil-a", MAC: "02:AA:AA:AA:AA:01", ESPHomeVersion: "2026.10.1",
			CompilationTime: "Nov 14 2026, 10:00:00", Model: "host", FriendlyName: "Sil A",
		}), "120573696c2d611a1130323a41413a41413a41413a41413a30312209323032362e31302e312a154e6f7620313420323032362c2031303a30303a30303204686f73746a0553696c2041"},
		{"SwitchCommand on", EncodeSwitchCommand(0x12345678, true), "0d785634121001"},
		{"SubscribeLogs level 5 dump_config false", EncodeSubscribeLogs(5, false), "0805"},
		{"SubscribeLogs level 5 dump_config true", EncodeSubscribeLogs(5, true), "08051001"},
		{"SubscribeLogsResponse", EncodeLog(5, []byte("hello")), "08051a0568656c6c6f"},
		{"SensorState missing", EncodeSensorState(0x12345678, 0, true), "0d785634121801"},
		{"TextSensorState missing", EncodeTextSensorState(0x12345678, "", true), "0d785634121801"},
	}
}

func TestGolden(t *testing.T) {
	for _, g := range goldens(t) {
		t.Run(g.name, func(t *testing.T) {
			if got := hex.EncodeToString(g.got); got != g.want {
				t.Errorf("bytes = %s, want %s", got, g.want)
			}
		})
	}
}

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestDecodeGolden decodes bytes the image produced, so a decoder is not
// checked only against its own encoder.
func TestDecodeGolden(t *testing.T) {
	states := []struct {
		name string
		typ  uint16
		hex  string
		want State
	}{
		{"sensor", SensorStateResponse, "0d785634121500409a44", State{Kind: KindSensor, Key: 0x12345678, Value: 1234}},
		{"sensor missing", SensorStateResponse, "0d785634121801", State{Kind: KindSensor, Key: 0x12345678, Missing: true}},
		{"text sensor", TextSensorStateResponse, "0d785634121203616263", State{Kind: KindTextSensor, Key: 0x12345678, Text: "abc"}},
		{"text sensor missing", TextSensorStateResponse, "0d785634121801", State{Kind: KindTextSensor, Key: 0x12345678, Missing: true}},
		{"switch", SwitchStateResponse, "0d785634121001", State{Kind: KindSwitch, Key: 0x12345678, Bool: true}},
		{"number", NumberStateResponse, "0d78563412150000003f", State{Kind: KindNumber, Key: 0x12345678, Value: 0.5}},
		{"text", TextStateResponse, "0d7856341212027879", State{Kind: KindText, Key: 0x12345678, Text: "xy"}},
		{"text empty", TextStateResponse, "0d78563412", State{Kind: KindText, Key: 0x12345678}},
	}
	for _, c := range states {
		t.Run("state "+c.name, func(t *testing.T) {
			got, err := DecodeState(c.typ, unhex(t, c.hex))
			if err != nil || got != c.want {
				t.Errorf("DecodeState = %+v, %v; want %+v", got, err, c.want)
			}
		})
	}

	ents := []struct {
		typ  uint16
		hex  string
		want Entity
	}{
		{ListEntitiesTextResponse, "0a0d6d657465725f636f6d6d616e6415785634121a0d4d6574657220436f6d6d616e6448ff01",
			Entity{Kind: KindText, Key: 0x12345678, ObjectID: "meter_command", Name: "Meter Command"}},
		{ListEntitiesNumberResponse, "0a016e15785634121a014e", Entity{Kind: KindNumber, Key: 0x12345678, ObjectID: "n", Name: "N"}},
		{ListEntitiesSwitchResponse, "0a017315785634121a0153", Entity{Kind: KindSwitch, Key: 0x12345678, ObjectID: "s", Name: "S"}},
		{ListEntitiesButtonResponse, "0a016215785634121a0142", Entity{Kind: KindButton, Key: 0x12345678, ObjectID: "b", Name: "B"}},
		{ListEntitiesSensorResponse, "0a0372706d15785634121a0352504d", Entity{Kind: KindSensor, Key: 0x12345678, ObjectID: "rpm", Name: "RPM"}},
		{ListEntitiesTextSensorResponse, "0a0a6d657465725f696e666f15785634121a0a4d6574657220496e666f",
			Entity{Kind: KindTextSensor, Key: 0x12345678, ObjectID: "meter_info", Name: "Meter Info"}},
	}
	for _, c := range ents {
		t.Run("entity "+c.want.Kind, func(t *testing.T) {
			got, err := DecodeEntity(c.typ, unhex(t, c.hex))
			if err != nil || got != c.want {
				t.Errorf("DecodeEntity = %+v, %v; want %+v", got, err, c.want)
			}
		})
	}

	t.Run("hello response", func(t *testing.T) {
		got, err := DecodeHelloResponse(unhex(t, "080110131a09323032362e31302e31220573696c2d61"))
		want := Hello{Major: 1, Minor: 19, ServerInfo: "2026.10.1", Name: "sil-a"}
		if err != nil || got != want {
			t.Errorf("DecodeHelloResponse = %+v, %v; want %+v", got, err, want)
		}
	})
}

func TestRoundTrip(t *testing.T) {
	t.Run("device info", func(t *testing.T) {
		in := DeviceInfo{Name: "n", MAC: "02:00:00:00:00:01", ESPHomeVersion: "2026.10.1", CompilationTime: "t", Model: "m", FriendlyName: "F"}
		got, err := DecodeDeviceInfo(EncodeDeviceInfo(in))
		if err != nil || got != in {
			t.Errorf("DecodeDeviceInfo = %+v, %v; want %+v", got, err, in)
		}
	})
	t.Run("sensor state missing", func(t *testing.T) {
		got, err := DecodeState(SensorStateResponse, EncodeSensorState(7, 0, true))
		if err != nil || got != (State{Kind: KindSensor, Key: 7, Missing: true}) {
			t.Errorf("DecodeState = %+v, %v", got, err)
		}
	})
	t.Run("sensor state value", func(t *testing.T) {
		got, err := DecodeState(SensorStateResponse, EncodeSensorState(7, -3.25, false))
		if err != nil || got != (State{Kind: KindSensor, Key: 7, Value: -3.25}) {
			t.Errorf("DecodeState = %+v, %v", got, err)
		}
	})
	t.Run("text sensor empty and missing", func(t *testing.T) {
		got, err := DecodeState(TextSensorStateResponse, EncodeTextSensorState(7, "", false))
		if err != nil || got != (State{Kind: KindTextSensor, Key: 7}) {
			t.Errorf("empty text = %+v, %v", got, err)
		}
		got, err = DecodeState(TextSensorStateResponse, EncodeTextSensorState(7, "", true))
		if err != nil || got != (State{Kind: KindTextSensor, Key: 7, Missing: true}) {
			t.Errorf("missing = %+v, %v", got, err)
		}
	})
	t.Run("log keeps the message bytes", func(t *testing.T) {
		msg := []byte("\x1b[0;32m[I][x:1]: caf\xc3\xa9 \x00 done")
		got, err := DecodeLog(EncodeLog(5, msg))
		if err != nil || got.Level != 5 || got.Message != string(msg) {
			t.Errorf("DecodeLog = %+v, %v", got, err)
		}
	})
	t.Run("text command", func(t *testing.T) {
		key, s, err := DecodeTextCommand(EncodeTextCommand(0xdeadbeef, "Q,1,0.5,6000"))
		if err != nil || key != 0xdeadbeef || s != "Q,1,0.5,6000" {
			t.Errorf("DecodeTextCommand = %#x %q %v", key, s, err)
		}
	})
	t.Run("entity kinds", func(t *testing.T) {
		for _, kind := range []string{KindSensor, KindSwitch, KindTextSensor, KindNumber, KindButton, KindText} {
			typ, b, err := EncodeListEntity(kind, 5, "o", "Ä ö")
			if err != nil {
				t.Fatal(err)
			}
			got, err := DecodeEntity(typ, b)
			if err != nil || got != (Entity{Kind: kind, Key: 5, ObjectID: "o", Name: "Ä ö"}) {
				t.Errorf("%s: DecodeEntity = %+v, %v", kind, got, err)
			}
		}
		if _, _, err := EncodeListEntity("fan", 1, "a", "b"); err == nil {
			t.Error("EncodeListEntity accepted an unknown kind")
		}
	})
}

func TestDecodeIsStrict(t *testing.T) {
	long := EncodeTextCommand(1, strings.Repeat("x", MaxString+1))
	cases := []struct {
		name string
		b    []byte
		want error
	}{
		{"truncated tag", []byte{0x80}, ErrTruncated},
		{"truncated fixed32", []byte{0x0d, 1, 2}, ErrTruncated},
		{"truncated varint", []byte{0x18}, ErrTruncated},
		{"truncated string", []byte{0x12, 0x05, 'a'}, ErrTruncated},
		{"group wire type", []byte{0x13}, ErrWireType},
		{"key with the wrong wire type", []byte{0x08, 0x01}, ErrWireType},
		{"string with the wrong wire type", []byte{0x15, 1, 2, 3, 4}, ErrWireType},
		{"string over the limit", long, ErrTooLong},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, _, err := DecodeTextCommand(c.b); !errors.Is(err, c.want) {
				t.Errorf("err = %v, want %v", err, c.want)
			}
		})
	}
	t.Run("field number zero", func(t *testing.T) {
		if _, _, err := DecodeTextCommand([]byte{0x00, 0x01}); err == nil {
			t.Error("field number 0 accepted")
		}
	})
	t.Run("unknown fields are skipped by wire type", func(t *testing.T) {
		// field 9 varint, field 10 length-delimited, field 11 fixed64, field 12 fixed32, then the command.
		b := []byte{0x48, 0x05, 0x52, 0x02, 'x', 'y', 0x59, 1, 2, 3, 4, 5, 6, 7, 8, 0x65, 1, 2, 3, 4}
		b = append(b, EncodeTextCommand(9, "ok")...)
		key, s, err := DecodeTextCommand(b)
		if err != nil || key != 9 || s != "ok" {
			t.Errorf("DecodeTextCommand = %d %q %v", key, s, err)
		}
	})
	t.Run("unknown message types", func(t *testing.T) {
		if _, err := DecodeEntity(1, nil); !errors.Is(err, ErrUnknownMessage) {
			t.Errorf("DecodeEntity err = %v", err)
		}
		if _, err := DecodeState(1, nil); !errors.Is(err, ErrUnknownMessage) {
			t.Errorf("DecodeState err = %v", err)
		}
	})
	t.Run("the tables agree", func(t *testing.T) {
		for _, typ := range []uint16{SensorStateResponse, SwitchStateResponse, TextSensorStateResponse, NumberStateResponse, TextStateResponse} {
			if !IsState(typ) {
				t.Errorf("IsState(%d) = false", typ)
			}
		}
		for _, typ := range []uint16{ListEntitiesSensorResponse, ListEntitiesSwitchResponse, ListEntitiesTextSensorResponse,
			ListEntitiesNumberResponse, ListEntitiesButtonResponse, ListEntitiesTextResponse} {
			if !IsListEntity(typ) {
				t.Errorf("IsListEntity(%d) = false", typ)
			}
		}
		if slices.ContainsFunc([]uint16{HelloResponse, PingRequest, ListEntitiesDoneResponse}, func(t uint16) bool { return IsState(t) || IsListEntity(t) }) {
			t.Error("a control message is classed as state or entity")
		}
	})
}
