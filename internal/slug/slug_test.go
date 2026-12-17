package slug

import "testing"

// Expected values were produced by running the original TypeScript implementation.
func TestCreate(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Hello World", "hello-world"},
		{"Ça va!", "ca-va"},
		{"مرحبا", "mrhba"},
		{"Привет мир", "privet-mir"},
		{"  spaced  out  ", "-spaced-out-"},
		{"!!!", ""},
		{"My_Link-2023", "my_link-2023"},
		{"Straße © Æon", "strasse-c-aeon"},
		{"a--b__c", "a-b__c"},
		{"ÜBER", "uber"},
		{"İstanbul", "istanbul"},
		{"ẞ big sharp", "-big-sharp"},
		{"日本語", ""},
		{"a b", "a-b"},
	}
	for _, c := range cases {
		if got := Create(c.in); got != c.want {
			t.Errorf("Create(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
