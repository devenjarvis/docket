package ledger_test

import (
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/acp"
	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/ledger"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// cents turns dollars into the spec's money, integer cents.
func cents(d float64) int64 { return int64(math.Round(d * 100)) }

func dollars(c int64) float64 { return float64(c) / 100 }

func at(date, clock string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", date+" "+clock)
	if err != nil {
		panic(err)
	}
	return t
}

// day is a moment inside the report periods the examples build.
var day = at("2026-11-10", "12:00")

// costUSD is a usage that reported a cost in US dollars.
func costUSD(model string, d float64) []acp.Usage {
	return []acp.Usage{{Model: model, Cost: d, Currency: "USD", HasCost: true}}
}

// report runs over a period that holds every entry the examples build.
func report(all []ledger.Entry, prices map[string]config.Price) ledger.Report {
	return ledger.Summarize(all, at("2026-11-01", "00:00"), at("2026-11-30", "00:00"), prices)
}

func strategy(r ledger.Report, name string) ledger.StrategyRow {
	for _, row := range r.Strategies {
		if row.Strategy == name {
			return row
		}
	}
	return ledger.StrategyRow{}
}

func lensRow(r ledger.Report, id string) ledger.LensRow {
	for _, row := range r.Lenses {
		if row.ID == id {
			return row
		}
	}
	return ledger.LensRow{}
}

func modelLensRun(id, name string, leads, kept int, failed bool) model.LensRun {
	r := model.LensRun{ID: id, Name: name, Model: "small", Leads: leads, Kept: kept, Seconds: 30, Failed: failed}
	if failed {
		r.Error = "the lens could not finish"
	}
	return r
}

// hasField says whether an entry has the field the spec names.
func hasField(e ledger.Entry, field string) bool {
	switch field {
	case "time":
		return !e.At.IsZero()
	}
	panic("unknown entry field " + field)
}

// READ-039: Adding, reading and clearing
func TestREAD_039(t *testing.T) {
	var l *ledger.Ledger
	var all []ledger.Entry
	brine.Scenario(t, specs.READ_039, "a03e", brine.NewSteps().
		Given("an empty ledger", func(s *brine.Step) {
			l = ledger.Open(t.TempDir())
		}).
		When("a {first} entry and then a {second} entry are added with no time", func(s *brine.Step) {
			for _, kind := range []string{s.Str("first"), s.Str("second")} {
				if err := l.Add(ledger.Entry{Kind: kind, Repo: "acme/web", Number: 1}); err != nil {
					t.Fatal(err)
				}
			}
		}).
		Then("reading the ledger gives {n} entries", func(s *brine.Step) {
			var err error
			all, err = l.All()
			s.NoError(err)
			s.Equal(len(all), s.Int("n"))
		}).
		And("the first has a {field}", func(s *brine.Step) {
			s.Assert(len(all) > 0 && hasField(all[0], s.Str("field")), "the first entry has a "+s.Str("field"))
		}).
		And("the second is {kind}", func(s *brine.Step) {
			s.Assert(len(all) > 1, "a second entry")
			if len(all) > 1 {
				s.Equal(all[1].Kind, s.Str("kind"))
			}
		}).
		And("after clearing it gives {n} entries", func(s *brine.Step) {
			s.NoError(l.Clear())
			got, err := l.All()
			s.NoError(err)
			s.Equal(len(got), s.Int("n"))
		}))
}

// READ-040: A broken line is skipped
func TestREAD_040(t *testing.T) {
	var l *ledger.Ledger
	var all []ledger.Entry
	var err error
	brine.Scenario(t, specs.READ_040, "967b", brine.NewSteps().
		Given("a ledger file with one valid {kind} line, the line {broken} and a line with no time", func(s *brine.Step) {
			l = ledger.Open(t.TempDir())
			lines := []string{
				`{"at":"2026-11-10T12:00:00Z","kind":"` + s.Str("kind") + `","repo":"acme/web","number":1}`,
				s.Str("broken"),
				`{"kind":"read","repo":"acme/web","number":2}`,
			}
			if err := os.WriteFile(l.Path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}).
		When("the ledger is read", func(s *brine.Step) {
			all, err = l.All()
		}).
		Then("it gives {n} entry", func(s *brine.Step) {
			s.NoError(err)
			s.Equal(len(all), s.Int("n"))
		}))
}

// READ-042: Signed reviews in the period and the period before
func TestREAD_042(t *testing.T) {
	var all []ledger.Entry
	var r ledger.Report
	brine.Scenario(t, specs.READ_042, "eda4", brine.NewSteps().
		Given("posted reviews on {d1}, {d2} and {d3} at {clock} and on {d4}", func(s *brine.Step) {
			for i, d := range []string{s.Date("d1"), s.Date("d2"), s.Date("d3")} {
				all = append(all, ledger.Entry{At: at(d, s.Time("clock")), Kind: ledger.KindPost, Repo: "acme/web", Number: i + 1, Event: "APPROVE"})
			}
			all = append(all, ledger.Entry{At: at(s.Date("d4"), "09:00"), Kind: ledger.KindPost, Repo: "acme/web", Number: 4, Event: "APPROVE"})
		}).
		When("a report runs from {from} {fromclock} to {to} {toclock}", func(s *brine.Step) {
			r = ledger.Summarize(all, at(s.Date("from"), s.Time("fromclock")), at(s.Date("to"), s.Time("toclock")), nil)
		}).
		Then("signed is {n}", func(s *brine.Step) {
			s.Equal(r.Signed, s.Int("n"))
		}).
		And("signed before is {n}", func(s *brine.Step) {
			s.Equal(r.SignedBefore, s.Int("n"))
		}))
}

// READ-043: Bucket size
func TestREAD_043(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_043, "515a", func(row *brine.RowSpec) *brine.Steps {
		var from, to time.Time
		var r ledger.Report
		return brine.NewSteps().
			Given("a report period of {days} days", func(s *brine.Step) {
				to = at("2026-11-28", "00:00")
				from = to.AddDate(0, 0, -s.Int("days"))
			}).
			When("the report is built", func(s *brine.Step) {
				all := []ledger.Entry{{At: to.Add(-time.Hour), Kind: ledger.KindPost, Repo: "acme/web", Number: 1, Event: "APPROVE"}}
				r = ledger.Summarize(all, from, to, nil)
			}).
			Then("its unit is {unit}", func(s *brine.Step) {
				s.Equal(r.Unit, s.Str("unit"))
			})
	})
}

// READ-044: Reads, failures and send-backs
func TestREAD_044(t *testing.T) {
	var all []ledger.Entry
	var r ledger.Report
	brine.Scenario(t, specs.READ_044, "c715", brine.NewSteps().
		Given("read entries taking {s1} seconds with {t1} try, {s2} seconds with {t2} tries, and a failed one taking {s3} seconds", func(s *brine.Step) {
			all = []ledger.Entry{
				{At: day, Kind: ledger.KindRead, Repo: "acme/web", Number: 1, Seconds: s.Int("s1"), Tries: s.Int("t1")},
				{At: day, Kind: ledger.KindRead, Repo: "acme/web", Number: 2, Seconds: s.Int("s2"), Tries: s.Int("t2")},
				{At: day, Kind: ledger.KindRead, Repo: "acme/web", Number: 3, Seconds: s.Int("s3"), Tries: 1, Failed: true},
			}
		}).
		When("the report is built", func(s *brine.Step) {
			r = report(all, nil)
		}).
		Then("reads is {n}", func(s *brine.Step) {
			s.Equal(r.Reads, s.Int("n"))
		}).
		And("reads failed is {n}", func(s *brine.Step) {
			s.Equal(r.ReadsFailed, s.Int("n"))
		}).
		And("the read median is {seconds} seconds", func(s *brine.Step) {
			s.Equal(r.ReadMedian, s.Int("seconds"))
		}).
		And("sent back is {n}", func(s *brine.Step) {
			s.Equal(r.SentBack, s.Int("n"))
		}))
}

// READ-045: Your time on posted reviews
func TestREAD_045(t *testing.T) {
	var all []ledger.Entry
	var r ledger.Report
	brine.Scenario(t, specs.READ_045, "020a", brine.NewSteps().
		Given("posted reviews with {first} and {second} seconds of your time, the first with {part1} {n1} and {part2} {n2}", func(s *brine.Step) {
			all = []ledger.Entry{
				{At: day, Kind: ledger.KindPost, Repo: "acme/web", Number: 1, Event: "APPROVE", YourSeconds: s.Int("first"),
					Time: map[string]int{s.Str("part1"): s.Int("n1"), s.Str("part2"): s.Int("n2")}},
				{At: day, Kind: ledger.KindPost, Repo: "acme/web", Number: 2, Event: "APPROVE", YourSeconds: s.Int("second")},
			}
		}).
		When("the report is built", func(s *brine.Step) {
			r = report(all, nil)
		}).
		Then("your median is {seconds} seconds", func(s *brine.Step) {
			s.Equal(r.YourMedian, s.Int("seconds"))
		}).
		And("your total is {seconds} seconds", func(s *brine.Step) {
			s.Equal(r.YourTotal, s.Int("seconds"))
		}).
		And("time on {part} is {n}", func(s *brine.Step) {
			s.Equal(r.TimeBy[s.Str("part")], s.Int("n"))
		}))
}

// READ-046: Reported, estimated and unpriced cost
func TestREAD_046(t *testing.T) {
	var all []ledger.Entry
	prices := map[string]config.Price{}
	var r ledger.Report
	brine.Scenario(t, specs.READ_046, "9f11", brine.NewSteps().
		Given("a read that reported {amount} in {currency}", func(s *brine.Step) {
			all = append(all, ledger.Entry{At: day, Kind: ledger.KindRead, Repo: "acme/web", Number: 1, Seconds: 60, Tries: 1,
				Usage: []acp.Usage{{Model: "Reader", Turns: 1, Cost: dollars(s.Money("amount")), Currency: s.Str("currency"), HasCost: true}}})
		}).
		And("a question on model {model} with {input} input and {output} output tokens over {turns} turn, priced for {priced} at {inprice} input and {outprice} output per million", func(s *brine.Step) {
			in, out := int64(s.Int("input")), int64(s.Int("output"))
			all = append(all, ledger.Entry{At: day, Kind: ledger.KindAsk, Repo: "acme/web", Number: 1,
				Usage: []acp.Usage{{Model: s.Str("model"), Turns: s.Int("turns"), Tokens: acp.Tokens{Total: in + out, Input: in, Output: out}}}})
			prices[s.Str("priced")] = config.Price{Input: dollars(s.Money("inprice")), Output: dollars(s.Money("outprice"))}
		}).
		And("a run on your own pull request on model {model} with {tokens} tokens over {turns} turn and no price", func(s *brine.Step) {
			n := int64(s.Int("tokens"))
			all = append(all, ledger.Entry{At: day, Kind: ledger.KindTend, Repo: "acme/web", Number: 2,
				Usage: []acp.Usage{{Model: s.Str("model"), Turns: s.Int("turns"), Tokens: acp.Tokens{Total: n, Input: n}}}})
		}).
		When("the report is built", func(s *brine.Step) {
			r = report(all, prices)
		}).
		Then("the reported cost is {amount}", func(s *brine.Step) {
			s.Equal(cents(r.Cost.Reported), s.Money("amount"))
		}).
		And("the estimated cost is {amount}", func(s *brine.Step) {
			s.Equal(cents(r.Cost.Estimated), s.Money("amount"))
		}).
		And("the total cost is {amount}", func(s *brine.Step) {
			s.Equal(cents(r.Cost.Total), s.Money("amount"))
		}).
		And("the unpriced models are {models}", func(s *brine.Step) {
			s.Equal(strings.Join(r.Cost.Unpriced, ", "), s.Str("models"))
		}).
		And("the {job} job cost {amount}", func(s *brine.Step) {
			s.Equal(cents(r.Cost.ByJob[s.Str("job")].Cost), s.Money("amount"))
		}).
		And("the {job} job cost {amount}", func(s *brine.Step) {
			s.Equal(cents(r.Cost.ByJob[s.Str("job")].Cost), s.Money("amount"))
		}).
		And("the {job} job has {runs} run", func(s *brine.Step) {
			s.Equal(r.Cost.ByJob[s.Str("job")].Runs, s.Int("runs"))
		}))
}

// READ-047: Estimating from prices
func TestREAD_047(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_047, "0012", func(row *brine.RowSpec) *brine.Steps {
		var p config.Price
		var est float64
		return brine.NewSteps().
			Given("a model priced {input} input, {output} output, {cacheread} cache read and {cachewrite} cache write per million tokens", func(s *brine.Step) {
				p = config.Price{Input: dollars(s.Money("input")), Output: dollars(s.Money("output")),
					CacheRead: dollars(s.Money("cacheread")), CacheWrite: dollars(s.Money("cachewrite"))}
			}).
			When("{n} {kind} tokens are estimated", func(s *brine.Step) {
				n := int64(s.Int("n"))
				var tk acp.Tokens
				switch s.Str("kind") {
				case "input":
					tk.Input = n
				case "output":
					tk.Output = n
				case "thought":
					tk.Thought = n
				case "cache read":
					tk.CacheRead = n
				case "cache write":
					tk.CacheWrite = n
				default:
					t.Fatalf("unknown kind of token %q", s.Str("kind"))
				}
				tk.Total = n
				est = ledger.Estimate(tk, p)
			}).
			Then("the estimate is {cost}", func(s *brine.Step) {
				s.Equal(cents(est), s.Money("cost"))
			})
	})
}

// READ-048: A cost in another currency
func TestREAD_048(t *testing.T) {
	var all []ledger.Entry
	var r ledger.Report
	brine.Scenario(t, specs.READ_048, "2317", brine.NewSteps().
		Given("a read that reported a cost of {n} in {currency}", func(s *brine.Step) {
			all = []ledger.Entry{{At: day, Kind: ledger.KindRead, Repo: "acme/web", Number: 1, Seconds: 60, Tries: 1,
				Usage: []acp.Usage{{Model: "Reader", Turns: 1, Cost: s.Num("n"), Currency: s.Str("currency"), HasCost: true}}}}
		}).
		When("the report is built", func(s *brine.Step) {
			r = report(all, nil)
		}).
		Then("the total cost is {amount}", func(s *brine.Step) {
			s.Equal(cents(r.Cost.Total), s.Money("amount"))
		}).
		And("the other currencies are {currencies}", func(s *brine.Step) {
			s.Equal(strings.Join(r.Cost.Other, ", "), s.Str("currencies"))
		}))
}

// READ-049: Cost per signed review
func TestREAD_049(t *testing.T) {
	var all []ledger.Entry
	var r ledger.Report
	brine.Scenario(t, specs.READ_049, "55d0", brine.NewSteps().
		Given("reading cost {reading}, questions cost {questions} and {signed} signed reviews in the period", func(s *brine.Step) {
			all = []ledger.Entry{
				{At: day, Kind: ledger.KindRead, Repo: "acme/web", Number: 1, Seconds: 60, Tries: 1, Usage: costUSD("Reader", dollars(s.Money("reading")))},
				{At: day, Kind: ledger.KindAsk, Repo: "acme/web", Number: 1, Usage: costUSD("Reader", dollars(s.Money("questions")))},
			}
			for i := 0; i < s.Int("signed"); i++ {
				all = append(all, ledger.Entry{At: day, Kind: ledger.KindPost, Repo: "acme/web", Number: i + 1, Event: "APPROVE"})
			}
		}).
		When("the report is built", func(s *brine.Step) {
			r = report(all, nil)
		}).
		Then("the cost per signed review is {amount}", func(s *brine.Step) {
			s.Equal(cents(r.Cost.PerSigned), s.Money("amount"))
		}))
}

// READ-050: Strategies side by side
func TestREAD_050(t *testing.T) {
	var all []ledger.Entry
	var r ledger.Report
	read := func(number int, strategy string, seconds, decisions int, usage []acp.Usage) ledger.Entry {
		return ledger.Entry{At: day, Kind: ledger.KindRead, Repo: "acme/web", Number: number, Strategy: strategy,
			Seconds: seconds, Tries: 1, Decisions: decisions, Usage: usage}
	}
	brine.Scenario(t, specs.READ_050, "9628", brine.NewSteps().
		Given("a read with no strategy taking {seconds} seconds with {decisions} decisions and costing {amount}", func(s *brine.Step) {
			all = append(all, read(1, "", s.Int("seconds"), s.Int("decisions"), costUSD("Reader", dollars(s.Money("amount")))))
		}).
		And("a {strategy} read taking {seconds} seconds with {decisions} decisions and costing {amount}", func(s *brine.Step) {
			all = append(all, read(2, s.Str("strategy"), s.Int("seconds"), s.Int("decisions"), costUSD("Reader", dollars(s.Money("amount")))))
		}).
		And("a failed {failed} read, and a {strategy} read taking {seconds} seconds with {decisions} decision and {dropped} dropped", func(s *brine.Step) {
			f := read(3, s.Str("failed"), 0, 0, nil)
			f.Failed = true
			all = append(all, f)
			c := read(4, s.Str("strategy"), s.Int("seconds"), s.Int("decisions"), nil)
			c.Dropped = s.Int("dropped")
			all = append(all, c)
		}).
		And("a posted review read by {strategy} with {decisions} decisions, {blocking} of them made blocking", func(s *brine.Step) {
			// The posted review is of the pull request that strategy read.
			number := 0
			for _, e := range all {
				if e.Strategy == s.Str("strategy") && !e.Failed {
					number = e.Number
				}
			}
			all = append(all, ledger.Entry{At: day.Add(time.Hour), Kind: ledger.KindPost, Repo: "acme/web", Number: number,
				Strategy: s.Str("strategy"), Event: "REQUEST_CHANGES", Decisions: s.Int("decisions"), Answered: s.Int("decisions"), Blocking: s.Int("blocking")})
		}).
		When("the report is built", func(s *brine.Step) {
			r = report(all, nil)
		}).
		Then("the strategies are {strategies}", func(s *brine.Step) {
			var got []string
			for _, row := range r.Strategies {
				got = append(got, row.Strategy)
			}
			s.Equal(strings.Join(got, ", "), s.Str("strategies"))
		}).
		And("{strategy} has {reads} read costing {amount} with {decisions} decisions", func(s *brine.Step) {
			row := strategy(r, s.Str("strategy"))
			s.Equal(row.Reads, s.Int("reads"))
			s.Equal(cents(row.Cost), s.Money("amount"))
			s.Equal(row.Decisions, s.Int("decisions"))
		}).
		And("{strategy} has a median read of {seconds} seconds, {signed} signed and {blocking} blocking of {decisions} signed decisions", func(s *brine.Step) {
			row := strategy(r, s.Str("strategy"))
			s.Equal(row.ReadMedian, s.Int("seconds"))
			s.Equal(row.Signed, s.Int("signed"))
			s.Equal(row.Blocking, s.Int("blocking"))
			s.Equal(row.SignedDecisions, s.Int("decisions"))
		}).
		And("{strategy} has {reads} reads, {failed} failed, {dropped} dropped and a median read of {seconds} seconds", func(s *brine.Step) {
			row := strategy(r, s.Str("strategy"))
			s.Equal(row.Reads, s.Int("reads"))
			s.Equal(row.Failed, s.Int("failed"))
			s.Equal(row.Dropped, s.Int("dropped"))
			s.Equal(row.ReadMedian, s.Int("seconds"))
		}))
}

// READ-051: Lenses side by side
func TestREAD_051(t *testing.T) {
	var all []ledger.Entry
	var r ledger.Report
	brine.Scenario(t, specs.READ_051, "0088", brine.NewSteps().
		Given("a {strategy} read whose lens {l1} named {name1} gave {leads1} leads and was kept {kept1} time, lens {l2} gave {leads2} leads and was kept {kept2} times, and lens {l3} failed", func(s *brine.Step) {
			e := ledger.Entry{At: day, Kind: ledger.KindRead, Repo: "acme/web", Number: 1, Strategy: s.Str("strategy"), Seconds: 120, Tries: 1, Decisions: 3}
			e.Lenses = append(e.Lenses,
				modelLensRun(s.Str("l1"), s.Str("name1"), s.Int("leads1"), s.Int("kept1"), false),
				modelLensRun(s.Str("l2"), "", s.Int("leads2"), s.Int("kept2"), false),
				modelLensRun(s.Str("l3"), "", 0, 0, true),
			)
			all = append(all, e)
		}).
		And("a posted review with {n1} decision from {l1} made blocking and {n2} from {l2}", func(s *brine.Step) {
			all = append(all, ledger.Entry{At: day.Add(time.Hour), Kind: ledger.KindPost, Repo: "acme/web", Number: 1, Strategy: "panel",
				Event: "REQUEST_CHANGES", Decisions: s.Int("n1") + s.Int("n2"), Answered: s.Int("n1") + s.Int("n2"), Blocking: s.Int("n1"),
				LensDecisions: map[string]int{s.Str("l1"): s.Int("n1"), s.Str("l2"): s.Int("n2")},
				LensBlocking:  map[string]int{s.Str("l1"): s.Int("n1")}})
		}).
		When("the report is built", func(s *brine.Step) {
			r = report(all, nil)
		}).
		Then("the first lens is {id}", func(s *brine.Step) {
			s.Assert(len(r.Lenses) > 0, "a lens row")
			if len(r.Lenses) > 0 {
				s.Equal(r.Lenses[0].ID, s.Str("id"))
			}
		}).
		And("{id} has {leads} leads, {kept} kept, {signed} signed and {blocking} blocking", func(s *brine.Step) {
			row := lensRow(r, s.Str("id"))
			s.Equal(row.Leads, s.Int("leads"))
			s.Equal(row.Kept, s.Int("kept"))
			s.Equal(row.Signed, s.Int("signed"))
			s.Equal(row.Blocking, s.Int("blocking"))
		}).
		And("{id} is named {name} with {blocking} blocking", func(s *brine.Step) {
			row := lensRow(r, s.Str("id"))
			s.Equal(row.Name, s.Str("name"))
			s.Equal(row.Blocking, s.Int("blocking"))
		}).
		And("{id} has {runs} run and {failed} failed", func(s *brine.Step) {
			row := lensRow(r, s.Str("id"))
			s.Equal(row.Runs, s.Int("runs"))
			s.Equal(row.Failed, s.Int("failed"))
		}))
}

// READ-059: The pair side by side
func TestREAD_059(t *testing.T) {
	var all []ledger.Entry
	var r ledger.Report
	brine.Scenario(t, specs.READ_059, "f85e", brine.NewSteps().
		Given("a {strategy} read whose merged brief had {blind} decision found only blind, {sighted} found only sighted and {both} found by both", func(s *brine.Step) {
			blind, sighted, both := s.Int("blind"), s.Int("sighted"), s.Int("both")
			all = append(all, ledger.Entry{At: day, Kind: ledger.KindRead, Repo: "acme/web", Number: 1, Strategy: s.Str("strategy"),
				Seconds: 120, Tries: 1, Readers: 2, Decisions: blind + sighted + both,
				OnlyBlind: blind, OnlySighted: sighted, Both: both})
		}).
		And("a {strategy} read with one reader and {decisions} decision", func(s *brine.Step) {
			all = append(all, ledger.Entry{At: day, Kind: ledger.KindRead, Repo: "acme/web", Number: 2, Strategy: s.Str("strategy"),
				Seconds: 60, Tries: 1, Readers: 1, Decisions: s.Int("decisions")})
		}).
		When("the report is built", func(s *brine.Step) {
			r = report(all, nil)
		}).
		Then("the strategies are {strategies}", func(s *brine.Step) {
			var got []string
			for _, row := range r.Strategies {
				got = append(got, row.Strategy)
			}
			s.Equal(strings.Join(got, ", "), s.Str("strategies"))
		}).
		And("{strategy} has {reads} reads, {one} of them with one reader", func(s *brine.Step) {
			row := strategy(r, s.Str("strategy"))
			s.Equal(row.Reads, s.Int("reads"))
			s.Equal(row.OneReader, s.Int("one"))
		}).
		And("{strategy} has {blind} found only blind, {sighted} found only sighted and {both} found by both", func(s *brine.Step) {
			row := strategy(r, s.Str("strategy"))
			s.Equal(row.OnlyBlind, s.Int("blind"))
			s.Equal(row.OnlySighted, s.Int("sighted"))
			s.Equal(row.Both, s.Int("both"))
		}))
}
