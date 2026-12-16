package schedule_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/schedule"
)

func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func utc(ts []time.Time) []string {
	var out []string
	for _, v := range ts {
		out = append(out, v.UTC().Format(time.RFC3339))
	}
	return out
}

func equal(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func fires(t *testing.T, expr, zone, after string, n int) []string {
	t.Helper()
	got, err := schedule.Preview(v1alpha1.ScheduleSpec{Schedule: expr, TimeZone: &zone}, at(t, after), n)
	if err != nil {
		t.Fatal(err)
	}
	return utc(got)
}

func TestParseRefusesWhatIsNotFiveFieldsAndAZone(t *testing.T) {
	for _, c := range []struct{ name, expr, zone, want string }{
		{"four fields", "9 * * 1-5", "UTC", "five"},
		{"six fields", "0 0 9 * * 1-5", "UTC", "five"},
		{"empty", "", "UTC", "five"},
		{"a macro", "@daily", "UTC", "five"},
		{"a zone prefix smuggled in", "CRON_TZ=Asia/Tokyo 0 9 * *", "UTC", ""},
		{"a zone prefix and five fields", "CRON_TZ=Asia/Tokyo 0 9 * * *", "UTC", "five"},
		{"a zone field smuggled in", "TZ=Asia/Tokyo 0 9 * *", "UTC", ""},
		{"a minute out of range", "60 * * * *", "UTC", ""},
		{"Local", "0 9 * * *", "Local", "Local"},
		{"an unknown zone", "0 9 * * *", "Mars/Olympus", "time zone"},
		{"a zone with a path escape", "0 9 * * *", "../etc/passwd", "time zone"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := schedule.Parse(c.expr, c.zone)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Parse(%q, %q) error = %v, want one containing %q", c.expr, c.zone, err, c.want)
			}
		})
	}
}

func TestAnEmptyZoneIsUTC(t *testing.T) {
	c, err := schedule.Parse("0 9 * * *", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Next(at(t, "2026-06-01T00:00:00Z")); !got.Equal(at(t, "2026-06-01T09:00:00Z")) {
		t.Fatalf("Next = %v", got)
	}
}

func TestNextFollowsTheZone(t *testing.T) {
	// 09:00 in Warsaw is 08:00Z in winter and 07:00Z in summer.
	equal(t, fires(t, "0 9 * * *", "Europe/Warsaw", "2026-01-10T00:00:00Z", 2), "2026-01-10T08:00:00Z", "2026-01-11T08:00:00Z")
	equal(t, fires(t, "0 9 * * *", "Europe/Warsaw", "2026-07-10T00:00:00Z", 2), "2026-07-10T07:00:00Z", "2026-07-11T07:00:00Z")
}

func TestNextIsStrictlyAfter(t *testing.T) {
	equal(t, fires(t, "0 9 * * *", "UTC", "2026-06-01T09:00:00Z", 1), "2026-06-02T09:00:00Z")
}

func TestNextUnderstandsRangesStepsListsAndNames(t *testing.T) {
	equal(t, fires(t, "*/15 9-10 * * MON-FRI", "UTC", "2026-06-05T10:50:00Z", 3), "2026-06-08T09:00:00Z", "2026-06-08T09:15:00Z", "2026-06-08T09:30:00Z")
	equal(t, fires(t, "0 0 1,15 * *", "UTC", "2026-06-02T00:00:00Z", 2), "2026-06-15T00:00:00Z", "2026-07-01T00:00:00Z")
}

func TestNextHasNoAnswerForADateThatNeverComes(t *testing.T) {
	c, err := schedule.Parse("0 0 30 2 *", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Next(at(t, "2026-01-01T00:00:00Z")); !got.IsZero() {
		t.Fatalf("Next = %v, want the zero time", got)
	}
}

func TestSpringForwardGapSkipsAWallClockTimeThatDoesNotExist(t *testing.T) {
	// New York, 2026-03-08: 02:00 jumps to 03:00, so 02:30 does not exist that day.
	equal(t, fires(t, "30 2 * * *", "America/New_York", "2026-03-06T12:00:00Z", 4),
		"2026-03-07T07:30:00Z", // 02:30 EST
		"2026-03-09T06:30:00Z", // 02:30 EDT, the 8th has none
		"2026-03-10T06:30:00Z",
		"2026-03-11T06:30:00Z")
	// Warsaw, 2026-03-29: 02:00 jumps to 03:00.
	equal(t, fires(t, "30 2 * * *", "Europe/Warsaw", "2026-03-27T12:00:00Z", 3),
		"2026-03-28T01:30:00Z", "2026-03-30T00:30:00Z", "2026-03-31T00:30:00Z")
}

func TestSpringForwardKeepsTheTimesAroundTheGap(t *testing.T) {
	equal(t, fires(t, "30 1,3 * * *", "America/New_York", "2026-03-08T00:00:00Z", 3),
		"2026-03-08T06:30:00Z", // 01:30 EST
		"2026-03-08T07:30:00Z", // 03:30 EDT
		"2026-03-09T05:30:00Z") // 01:30 EDT
}

func TestHourlyAndHalfHourlyFollowElapsedTimeAcrossTheGap(t *testing.T) {
	equal(t, fires(t, "0 * * * *", "America/New_York", "2026-03-08T05:30:00Z", 4),
		"2026-03-08T06:00:00Z", "2026-03-08T07:00:00Z", "2026-03-08T08:00:00Z", "2026-03-08T09:00:00Z")
	equal(t, fires(t, "*/30 * * * *", "America/New_York", "2026-03-08T06:00:00Z", 4),
		"2026-03-08T06:30:00Z", "2026-03-08T07:00:00Z", "2026-03-08T07:30:00Z", "2026-03-08T08:00:00Z")
}

func TestFallBackRepeatFiresAtEachOccurrenceOfTheWallClockTime(t *testing.T) {
	// New York, 2026-11-01: 02:00 EDT falls back to 01:00 EST, so 01:30 happens twice.
	equal(t, fires(t, "30 1 * * *", "America/New_York", "2026-10-31T12:00:00Z", 4),
		"2026-11-01T05:30:00Z", // 01:30 EDT
		"2026-11-01T06:30:00Z", // 01:30 EST
		"2026-11-02T06:30:00Z", // 01:30 EST
		"2026-11-03T06:30:00Z")
	// Warsaw, 2026-10-25: 03:00 CEST falls back to 02:00 CET, so 02:30 happens twice.
	equal(t, fires(t, "30 2 * * *", "Europe/Warsaw", "2026-10-24T12:00:00Z", 3),
		"2026-10-25T00:30:00Z", "2026-10-25T01:30:00Z", "2026-10-26T01:30:00Z")
}

func TestFallBackKeepsHourlyTimesEvenlySpaced(t *testing.T) {
	equal(t, fires(t, "0 * * * *", "America/New_York", "2026-11-01T03:30:00Z", 5),
		"2026-11-01T04:00:00Z", "2026-11-01T05:00:00Z", "2026-11-01T06:00:00Z", "2026-11-01T07:00:00Z", "2026-11-01T08:00:00Z")
}

func TestTheZoneDataIsEmbedded(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			if imp.Path.Value == `"time/tzdata"` {
				return
			}
		}
	}
	t.Fatal("no source file imports time/tzdata: an image without zone files could not load IANA zones")
}

func TestPreviewListsTheNextRunsInTheZone(t *testing.T) {
	zone := "Europe/Warsaw"
	got, err := schedule.Preview(v1alpha1.ScheduleSpec{Schedule: "0 9 * * *", TimeZone: &zone}, at(t, "2026-06-01T00:00:00Z"), 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Location().String() != zone || got[0].Format(time.RFC3339) != "2026-06-01T09:00:00+02:00" {
		t.Fatalf("got %v", got)
	}
}

func TestPreviewRefusesBadCountsAndBadSpecs(t *testing.T) {
	spec := v1alpha1.ScheduleSpec{Schedule: "0 9 * * *"}
	for _, n := range []int{0, -1, schedule.MaxPreview + 1} {
		if _, err := schedule.Preview(spec, time.Now(), n); err == nil {
			t.Errorf("Preview n=%d: want an error", n)
		}
	}
	if got, err := schedule.Preview(spec, time.Now(), schedule.MaxPreview); err != nil || len(got) != schedule.MaxPreview {
		t.Errorf("Preview n=%d: %d results, %v", schedule.MaxPreview, len(got), err)
	}
	if _, err := schedule.Preview(v1alpha1.ScheduleSpec{Schedule: "nope"}, time.Now(), 1); err == nil {
		t.Error("want an error for a bad schedule")
	}
	never := v1alpha1.ScheduleSpec{Schedule: "0 0 30 2 *"}
	got, err := schedule.Preview(never, at(t, "2026-01-01T00:00:00Z"), 3)
	if err != nil || len(got) != 0 {
		t.Errorf("a schedule that never fires previews %v, %v; want nothing", got, err)
	}
}

func TestValidate(t *testing.T) {
	local := "Local"
	if err := schedule.Validate(v1alpha1.ScheduleSpec{Schedule: "0 9 * * *"}); err != nil {
		t.Errorf("a valid spec: %v", err)
	}
	if err := schedule.Validate(v1alpha1.ScheduleSpec{Schedule: "0 9 * * *", TimeZone: &local}); err == nil {
		t.Error("Local must be refused")
	}
}

func TestDue(t *testing.T) {
	skip, runOnce := v1alpha1.MissedSkip, v1alpha1.MissedRunOnce
	yes := true
	// Hourly at minute 0, in UTC.
	spec := func(missed *v1alpha1.MissedPolicy, suspend *bool) v1alpha1.ScheduleSpec {
		return v1alpha1.ScheduleSpec{Schedule: "0 * * * *", Missed: missed, Suspend: suspend}
	}
	for _, c := range []struct {
		name        string
		spec        v1alpha1.ScheduleSpec
		last, now   string
		run         bool
		catchUp     bool
		fire        string
		skipped     int
		advance     string
		next        string
		reasonWords string
	}{
		{name: "nothing is due before the next fire", spec: spec(nil, nil), last: "2026-06-01T10:00:00Z", now: "2026-06-01T10:59:59Z", next: "2026-06-01T11:00:00Z"},
		{name: "a fire at this very second is due", spec: spec(nil, nil), last: "2026-06-01T10:00:00Z", now: "2026-06-01T11:00:00Z", run: true, fire: "2026-06-01T11:00:00Z", advance: "2026-06-01T11:00:00Z", next: "2026-06-01T12:00:00Z"},
		{name: "a fire a few seconds late is on time", spec: spec(nil, nil), last: "2026-06-01T10:00:00Z", now: "2026-06-01T11:00:07Z", run: true, fire: "2026-06-01T11:00:00Z", advance: "2026-06-01T11:00:00Z", next: "2026-06-01T12:00:00Z"},
		{name: "one fire a minute late is a catch-up", spec: spec(nil, nil), last: "2026-06-01T10:00:00Z", now: "2026-06-01T11:01:00Z", run: true, catchUp: true, fire: "2026-06-01T11:00:00Z", advance: "2026-06-01T11:00:00Z", next: "2026-06-01T12:00:00Z"},
		{name: "ten minutes of downtime gives exactly one catch-up run", spec: spec(&runOnce, nil), last: "2026-06-01T10:00:00Z", now: "2026-06-01T11:10:00Z", run: true, catchUp: true, fire: "2026-06-01T11:00:00Z", advance: "2026-06-01T11:00:00Z", next: "2026-06-01T12:00:00Z"},
		{name: "many missed fires give one run, on the latest slot", spec: spec(nil, nil), last: "2026-06-01T10:00:00Z", now: "2026-06-01T15:20:00Z", run: true, catchUp: true, fire: "2026-06-01T15:00:00Z", skipped: 4, advance: "2026-06-01T15:00:00Z", next: "2026-06-01T16:00:00Z"},
		{name: "Skip drops a late fire and moves on", spec: spec(&skip, nil), last: "2026-06-01T10:00:00Z", now: "2026-06-01T11:10:00Z", skipped: 1, advance: "2026-06-01T11:00:00Z", next: "2026-06-01T12:00:00Z", reasonWords: "missed"},
		{name: "Skip still runs the fire that is on time", spec: spec(&skip, nil), last: "2026-06-01T10:00:00Z", now: "2026-06-01T11:00:03Z", run: true, fire: "2026-06-01T11:00:00Z", advance: "2026-06-01T11:00:00Z", next: "2026-06-01T12:00:00Z"},
		{name: "Skip runs the on-time latest slot after a long downtime and drops the rest", spec: spec(&skip, nil), last: "2026-06-01T10:00:00Z", now: "2026-06-01T13:00:30Z", run: true, catchUp: true, fire: "2026-06-01T13:00:00Z", skipped: 2, advance: "2026-06-01T13:00:00Z", next: "2026-06-01T14:00:00Z"},
		{name: "a suspended schedule runs nothing and drops what passed", spec: spec(nil, &yes), last: "2026-06-01T10:00:00Z", now: "2026-06-01T12:00:00Z", skipped: 2, advance: "2026-06-01T12:00:00Z", next: "2026-06-01T13:00:00Z", reasonWords: "suspended"},
		{name: "a suspended schedule with nothing due changes nothing", spec: spec(nil, &yes), last: "2026-06-01T10:00:00Z", now: "2026-06-01T10:30:00Z", next: "2026-06-01T11:00:00Z"},
		{name: "a schedule that never ran is not behind", spec: spec(nil, nil), last: "0001-01-01T00:00:00Z", now: "2026-06-01T10:30:00Z", next: "2026-06-01T11:00:00Z"},
		{name: "a clock that went backwards fires nothing", spec: spec(nil, nil), last: "2026-06-01T12:00:00Z", now: "2026-06-01T10:30:00Z", next: "2026-06-01T13:00:00Z"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := schedule.Due(c.spec, at(t, c.last), at(t, c.now))
			if err != nil {
				t.Fatal(err)
			}
			wantTime := func(s string) time.Time {
				if s == "" {
					return time.Time{}
				}
				return at(t, s)
			}
			if got.Run != c.run || got.CatchUp != c.catchUp || got.Skipped != c.skipped ||
				!got.FireTime.Equal(wantTime(c.fire)) || !got.Advance.Equal(wantTime(c.advance)) || !got.Next.Equal(wantTime(c.next)) {
				t.Fatalf("got %+v\nwant run=%v catchUp=%v fire=%q skipped=%d advance=%q next=%q", got, c.run, c.catchUp, c.fire, c.skipped, c.advance, c.next)
			}
			if c.reasonWords != "" && !strings.Contains(got.Reason, c.reasonWords) {
				t.Fatalf("reason %q lacks %q", got.Reason, c.reasonWords)
			}
		})
	}
}

func TestDueUsesTheZoneOfTheSchedule(t *testing.T) {
	zone := "Europe/Warsaw"
	spec := v1alpha1.ScheduleSpec{Schedule: "0 9 * * *", TimeZone: &zone}
	got, err := schedule.Due(spec, at(t, "2026-07-01T07:00:00Z"), at(t, "2026-07-02T07:00:00Z"))
	if err != nil || !got.Run || !got.FireTime.Equal(at(t, "2026-07-02T07:00:00Z")) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestDueAfterTheGapDayDoesNotInventAFire(t *testing.T) {
	zone := "America/New_York"
	spec := v1alpha1.ScheduleSpec{Schedule: "30 2 * * *", TimeZone: &zone}
	got, err := schedule.Due(spec, at(t, "2026-03-07T07:30:00Z"), at(t, "2026-03-08T12:00:00Z"))
	if err != nil || got.Run || got.Skipped != 0 || !got.Next.Equal(at(t, "2026-03-09T06:30:00Z")) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestDueFollowsEveryMinuteSchedulesAfterLongDowntime(t *testing.T) {
	spec := v1alpha1.ScheduleSpec{Schedule: "* * * * *"}
	got, err := schedule.Due(spec, at(t, "2026-06-01T00:00:00Z"), at(t, "2026-06-02T00:00:30Z"))
	if err != nil || !got.Run || !got.CatchUp || got.Skipped != 1439 || !got.FireTime.Equal(at(t, "2026-06-02T00:00:00Z")) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestDueRefusesABadSpec(t *testing.T) {
	if _, err := schedule.Due(v1alpha1.ScheduleSpec{Schedule: "nope"}, time.Now(), time.Now()); err == nil {
		t.Fatal("want an error")
	}
}
