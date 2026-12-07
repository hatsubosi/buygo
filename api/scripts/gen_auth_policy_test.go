package main

import "testing"

func TestToAccessLevel(t *testing.T) {
	tests := []struct {
		comment string
		want    string
	}{
		{"Public", "accessPublic"},
		{"  public  ", "accessPublic"},
		{"Authenticated", "accessAuthenticated"},
		{"Admin only", "accessSysAdmin"},
		{"Admin", "accessSysAdmin"},
		{"Authenticated (organizer, sysadmin, or creator/manager of anything)", "accessAuthenticated"},
		{"Authenticated (creator or manager; public pages are not affected)", "accessAuthenticated"},
		{"Authenticated (the member; admin only for refunds)", "accessAuthenticated"},
		{"Authenticated (outer (nested public) public)", "accessAuthenticated"},
		{"Public (guests see less)", "accessPublic"},
		{"Admin only (sysadmin)", "accessSysAdmin"},
		{"", "accessAuthenticated"},
		{"something unknown", "accessAuthenticated"},
	}
	for _, tt := range tests {
		if got := toAccessLevel(tt.comment); got != tt.want {
			t.Errorf("toAccessLevel(%q) = %s, want %s", tt.comment, got, tt.want)
		}
	}
}
