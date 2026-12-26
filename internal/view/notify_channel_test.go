package view

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"lanflow/internal/app"
)

// phoneSystemRows are the rows of the event table that become notifications of
// a phone's system, by event, as events.go writes them: their key and category.
func phoneSystemRows(t *testing.T) map[string][2]string {
	t.Helper()
	src, err := os.ReadFile("../app/events.go")
	if err != nil {
		t.Fatal(err)
	}
	head := regexp.MustCompile(`^(\w+), key: "([^"]+)"`)
	category := regexp.MustCompile(`category: (\w+)`)
	rows := map[string][2]string{}
	table, _, _ := strings.Cut(string(src), "\n}\n\nvar eventByID")
	for _, row := range strings.Split(table, "\n\t{id: ")[1:] {
		if m := head.FindStringSubmatch(row); m != nil && strings.Contains(row, "system: true") && !strings.Contains(row, "onlyDesktop") {
			rows[m[1]] = [2]string{m[2], category.FindStringSubmatch(row)[1]}
		}
	}
	if len(rows) < 10 || rows["EvVPNTaken"][0] != "conn" {
		t.Fatalf("the table reads as %v", rows)
	}
	return rows
}

// TestAndroidFiling: a notification goes to the channel of the switch that its
// notice is under, and a locked screen shows no text of it that may name a
// subscription, a node or a network (specs/notifications §7).
func TestAndroidFiling(t *testing.T) {
	rows := phoneSystemRows(t)
	for ev, row := range rows {
		n := sysNote{Key: row[0], Title: "「备用机场」更新失败", Body: "东京 03"}
		subs, locked := androidFiling(n)
		if want := row[1] == "CategorySubs"; subs != want || !want && row[1] != "CategoryConn" {
			t.Errorf("%s (%s): under subscriptions: %v", ev, row[1], subs)
		}
		if subs && (strings.Contains(locked, "备用机场") || locked == "") || strings.Contains(locked, "东京") {
			t.Errorf("%s: a locked screen shows %q", ev, locked)
		}
	}

	// The titles of the others show there: each is always the same.
	raise := regexp.MustCompile(`NewNotice\((Ev\w+), ([^\n]*)`)
	files, _ := filepath.Glob("../app/*.go")
	seen := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range raise.FindAllStringSubmatch(string(src), -1) {
			if rows[m[1]][1] != "CategoryConn" {
				continue
			}
			seen[m[1]] = true
			if !regexp.MustCompile(`^i18n\.T\("[^"]*"\), `).MatchString(m[2]) {
				t.Errorf("%s: the title of %s is not always the same: %s", f, m[1], m[2])
			}
		}
	}
	for ev, row := range rows {
		if row[1] == "CategoryConn" && !seen[ev] {
			t.Errorf("%s: not found where it is raised", ev)
		}
	}
}

// TestHostileTap: any app can open Lanflow as a tapped notification does. What
// it says is a key of the table, which leads to a page, or nothing.
func TestHostileTap(t *testing.T) {
	for _, id := range []string{"", "conn ", "notice:conn", "sync.", "sub:x", "../conn", "lanflow://import?url=x", strings.Repeat("conn", 1<<16)} {
		if arg, ok := ClickedNotification(id); ok {
			t.Errorf("%.20q opens %q", id, arg)
		}
	}
	for ev, row := range phoneSystemRows(t) {
		switch p := app.PlaceOf(row[0]); p {
		case app.PlaceOverview, app.PlaceSubs, app.PlaceSync, app.PlaceTUN:
		default:
			t.Errorf("%s leads to %q, which is no page alone", ev, p)
		}
	}
}
