package perm

import "testing"

func TestCanEdit(t *testing.T) {
	open, community, staff := PresetByID("open"), PresetByID("community"), PresetByID("staff")
	cases := []struct {
		role   Role
		p      Preset
		ok     bool
		premod bool
	}{
		{Guest, open, false, false},
		{User, open, false, false}, // contribute = 0 until e-mail is confirmed
		{Verified, open, true, true},
		{Verified, community, true, false}, // level 1 is in [1, 2]
		{Verified, staff, false, false},
		{Trusted, community, true, false},
		{Moderator, staff, true, false}, // edit_all
		{Admin, open, true, false},
	}
	for _, c := range cases {
		got := CanEdit(c.role, c.p)
		if got.OK != c.ok || got.Premod != c.premod {
			t.Errorf("%s/%s: got %+v, want ok=%v premod=%v", c.role, c.p.ID, got, c.ok, c.premod)
		}
	}
}

func TestMatrixIsComplete(t *testing.T) {
	for _, r := range Roles {
		if _, ok := Matrix[r.ID]; !ok {
			t.Errorf("role %s missing from matrix", r.ID)
		}
		for _, p := range Perms {
			v := Value(r.ID, p.ID)
			max := 1
			if p.Levels != nil {
				max = len(p.Levels) - 1
			}
			if v < 0 || v > max {
				t.Errorf("%s.%s = %d out of range", r.ID, p.ID, v)
			}
		}
	}
	if Can(Moderator, ManageRoles, 1) || !Can(Admin, ManageRoles, 1) {
		t.Error("only admins manage roles")
	}
}
