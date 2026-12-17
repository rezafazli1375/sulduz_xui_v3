package service

import "testing"

func TestGetListenPort(t *testing.T) {
	cases := []struct {
		name    string
		xuiPort string
		want    int
	}{
		// 1302 is the fork's default webPort on a fresh database.
		{"XUI_PORT unset", "", 1302},
		{"valid XUI_PORT", "8443", 8443},
		{"XUI_PORT not a number", "abc", 1302},
		{"XUI_PORT out of range", "70000", 1302},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupConflictDB(t)
			t.Setenv("XUI_PORT", tc.xuiPort)
			got, err := (&SettingService{}).GetListenPort()
			if err != nil {
				t.Fatalf("GetListenPort: %v", err)
			}
			if got != tc.want {
				t.Fatalf("GetListenPort() = %d, want %d", got, tc.want)
			}
		})
	}
}
