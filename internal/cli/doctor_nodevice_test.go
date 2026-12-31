package cli

import (
	"context"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/i18n"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func TestDoctorWithoutAdapterChecksNothingElse(t *testing.T) {
	var got []string
	checkDoctorNetwork(context.Background(), i18n.For(i18n.LangEN), &wifi.MockAdapter{}, config.Default(),
		func(status, name, detail, _ string) { got = append(got, status+" "+name+": "+detail) })
	if len(got) != 1 || got[0] != "fail wireless device: no wireless device found" {
		t.Fatalf("checks = %q", got)
	}
}
