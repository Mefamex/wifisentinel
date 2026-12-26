package config

import (
	"fmt"
	"strconv"
	"testing"
)

func TestDescribeMatchesSetAndValidate(t *testing.T) {
	infos := Describe()
	if len(infos) != len(Keys()) {
		t.Fatalf("got %d entries, want %d", len(infos), len(Keys()))
	}
	for _, info := range infos {
		if info.Default == nil || info.Type == "" {
			t.Errorf("%s: incomplete: %+v", info.Key, info)
		}
		check := func(value string, ok bool) {
			cfg := Default()
			err := Set(&cfg, info.Key, value)
			if err == nil {
				err = cfg.Validate()
			}
			if (err == nil) != ok {
				t.Errorf("%s=%s: err=%v, want ok=%v", info.Key, value, err, ok)
			}
		}
		if info.Min != nil {
			check(strconv.Itoa(*info.Min), true)
			check(fmt.Sprint(*info.Min-1), false)
		}
		if info.Max != nil {
			check(strconv.Itoa(*info.Max), true)
			check(fmt.Sprint(*info.Max+1), false)
		}
		for _, v := range info.Values {
			check(v, true)
		}
	}
}
