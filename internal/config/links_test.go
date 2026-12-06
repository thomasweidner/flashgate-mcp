package config

import "testing"

func TestRootLinkPolicyComposition(t *testing.T) {
	root := documentWithRoot(t, t.TempDir())
	for _, tc := range []struct {
		name, fields string
		want         bool
	}{
		{"default", "", false},
		{"direct true", "work.follow_symbolic_links=true\n", true},
		{"direct false", "work.follow_symbolic_links=false\n", false},
		{"inherited true", "work.policy_id='p'\n[policy.p]\nfollow_symbolic_links=true\n", true},
		{"inherited false", "work.policy_id='p'\n[policy.p]\nfollow_symbolic_links=false\n", false},
		{"override false", "work.policy_id='p'\nwork.follow_symbolic_links=false\n[policy.p]\nfollow_symbolic_links=true\n", false},
		{"override true", "work.policy_id='p'\nwork.follow_symbolic_links=true\n[policy.p]\nfollow_symbolic_links=false\n", true},
		{"unused", "[policy.p]\nfollow_symbolic_links=true\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode([]byte(root+tc.fields), Direct)
			if err != nil {
				t.Fatal(err)
			}
			snapshot := cfg.Files().Roots()
			if snapshot[0].FollowSymlinks != tc.want || !snapshot[0].Access.Equal(cfg.Profile().Policy().Grants()) {
				t.Fatal(snapshot)
			}
			snapshot[0].FollowSymlinks = !tc.want
			if cfg.Files().Roots()[0].FollowSymlinks != tc.want {
				t.Fatal("mutable snapshot")
			}
		})
	}
}

func TestRootLinkPolicyRejectsInvalidTypesAndGlobalAuthority(t *testing.T) {
	root := documentWithRoot(t, t.TempDir())
	for _, fields := range []string{
		"work.follow_symbolic_links='true'\n", "work.follow_symbolic_links=1\n",
		"work.follow_symbolic_links=[]\n", "work.follow_symbolic_links={}\n",
		"work.Follow_Symlinks=true\n", "work.follow_symbolic_links=true\nwork.follow_symbolic_links=false\n",
		"[policy.unused]\nfollow_symbolic_links='false'\n", "[policy.unused]\nfollow_symbolic_links=0\n",
		"[security]\nfollow_symbolic_links=false\n", "[security]\nfollow_symbolic_links=true\n",
		"follow_symbolic_links=true\n",
	} {
		_, err := Decode([]byte(root+fields), Direct)
		assertCategory(t, err, CategoryInvalidConfig)
	}
}
