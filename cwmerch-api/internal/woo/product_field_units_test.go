package woo

import (
	"reflect"
	"testing"
)

func TestWithUnits(t *testing.T) {
	fields := []ProductField{
		{Key: "p_contenance", Label: "Contenance", Type: "number", Visible: true, UnitField: "p_contenance_mesure"},
		{Key: "p_contenance_mesure", Label: "Contenance (Unité de mesure)", Type: "choice", Visible: true},
		{Key: "p_utilisation", Label: "Utilisation", Type: "text", Visible: true},
	}
	got := withUnits(fields, map[string]string{"p_contenance": "230", "p_contenance_mesure": "g", "p_utilisation": "Visage"})
	want := []ProductFieldValue{
		{Key: "p_contenance", Label: "Contenance", Type: "number", Placement: "", Value: "230 g"},
		{Key: "p_utilisation", Label: "Utilisation", Type: "text", Value: "Visage"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	// no value: the unit shows alone (nothing to join it to)
	got = withUnits(fields, map[string]string{"p_contenance_mesure": "ml"})
	if len(got) != 1 || got[0].Key != "p_contenance_mesure" || got[0].Value != "ml" {
		t.Fatalf("unit alone: %+v", got)
	}
	// no unit: the bare value
	got = withUnits(fields, map[string]string{"p_contenance": "250"})
	if len(got) != 1 || got[0].Value != "250" {
		t.Fatalf("no unit: %+v", got)
	}
}

func TestPairUnitFields(t *testing.T) {
	fields := []ProductField{{Key: "p_contenance"}, {Key: "p_contenance_mesure"}, {Key: "poids"}, {Key: "poids_unit"}, {Key: "x"}}
	pairUnitFields(fields, []ProductField{{Key: "x", UnitField: "gone"}})
	got := []string{}
	for _, f := range fields {
		got = append(got, f.UnitField)
	}
	if want := []string{"p_contenance_mesure", "", "poids_unit", "", ""}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	// the previous choice wins
	fields = []ProductField{{Key: "a"}, {Key: "a_mesure"}, {Key: "b"}}
	pairUnitFields(fields, []ProductField{{Key: "a", UnitField: "b"}})
	if fields[0].UnitField != "b" {
		t.Fatalf("kept: %+v", fields)
	}
}

func TestCheckUnitFields(t *testing.T) {
	ok := []ProductField{{Key: "a", UnitField: "b"}, {Key: "b"}}
	if err := checkUnitFields(ok); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]ProductField{
		"missing": {{Key: "a", UnitField: "z"}},
		"self":    {{Key: "a", UnitField: "a"}},
		"chained": {{Key: "a", UnitField: "b"}, {Key: "b", UnitField: "c"}, {Key: "c"}},
	} {
		if checkUnitFields(bad) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
