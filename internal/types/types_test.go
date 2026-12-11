package types

import "testing"

func TestSizes(t *testing.T) {
	cases := []struct {
		t    Type
		size int
		str  string
	}{
		{TU8, 1, "u8"}, {TI16, 2, "i16"}, {TU24, 3, "u24"}, {TFx88, 2, "fx8_8"},
		{&Pointer{Elem: TU8}, 2, "*u8"},
		{&Pointer{Far: true, Elem: TU16}, 3, "far *u16"},
		{&Array{Elem: TU16, Len: 10}, 20, "u16[10]"},
	}
	for _, c := range cases {
		if c.t.Size() != c.size || c.t.String() != c.str {
			t.Errorf("%s: size=%d str=%q", c.str, c.t.Size(), c.t.String())
		}
	}
}

func TestStructLayout(t *testing.T) {
	s := &Struct{Name: "Player"}
	s.AddField("x", TU8)
	s.AddField("score", TU16)
	s.AddField("ptr", &Pointer{Far: true, Elem: TU8})
	if s.Size() != 6 {
		t.Errorf("サイズ: %d", s.Size())
	}
	if f := s.FieldByName("ptr"); f == nil || f.Offset != 3 {
		t.Errorf("ptr のオフセット: %+v", f)
	}
	if s.FieldByName("none") != nil {
		t.Error("存在しないフィールドが見つかりました")
	}
	arr := &Array{Elem: s, Len: 4}
	if arr.Size() != 24 {
		t.Errorf("構造体配列のサイズ: %d", arr.Size())
	}
}

func TestIdentical(t *testing.T) {
	if !Identical(&Pointer{Elem: TU8}, &Pointer{Elem: TU8}) {
		t.Error("*u8 と *u8 が違う型になっています")
	}
	if Identical(&Pointer{Elem: TU8}, &Pointer{Far: true, Elem: TU8}) {
		t.Error("*u8 と far *u8 が同じ型になっています")
	}
	if Identical(&Array{Elem: TU8, Len: 2}, &Array{Elem: TU8, Len: 3}) {
		t.Error("長さの違う配列が同じ型になっています")
	}
	if Identical(TU8, TI8) {
		t.Error("u8 と i8 が同じ型になっています")
	}
}

func TestRangeAndPredicates(t *testing.T) {
	if lo, hi, ok := Range(TI8); !ok || lo != -128 || hi != 127 {
		t.Errorf("i8: %d %d", lo, hi)
	}
	if _, _, ok := Range(TBool); ok {
		t.Error("bool に範囲があります")
	}
	if !IsInteger(TUntypedInt) || IsInteger(TFx88) || !IsNumeric(TFx88) {
		t.Error("IsInteger/IsNumeric")
	}
	if !IsSigned(TFx88) || IsSigned(TU16) {
		t.Error("IsSigned")
	}
}
