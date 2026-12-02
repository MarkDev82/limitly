package tokens

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/atomicfile"
)

// On disk (all numbers, no text beyond the provider id and a model name):
//
//	tokens/<provider>-YYYY-MM.json  {"v":1,"provider":"claude","hours":{"494650":{"claude-opus-5":{"i":12,"o":3400,"r":120000,"w":2000,"n":3}}}}
//	tokens/state.json               {"v":1,"providers":{"claude":{"algo":1,"scannedThrough":"…","passAt":"…","first":"…"}}}

type cnt struct {
	I int64 `json:"i"`
	O int64 `json:"o"`
	R int64 `json:"r"`
	W int64 `json:"w"`
	N int32 `json:"n"`
}

func toCnt(c Counts) cnt     { return cnt{c.In, c.Out, c.CR, c.CW, c.N} }
func (c cnt) counts() Counts { return Counts{In: c.I, Out: c.O, CR: c.R, CW: c.W, N: c.N} }

type monthDoc struct {
	V        int                       `json:"v"`
	Provider string                    `json:"provider"`
	Hours    map[string]map[string]cnt `json:"hours"`
}

type provState struct {
	Algo           int       `json:"algo"`
	ScannedThrough time.Time `json:"scannedThrough"`
	PassAt         time.Time `json:"passAt"`
	First          time.Time `json:"first"`
}

type stateDoc struct {
	V         int                  `json:"v"`
	Providers map[string]provState `json:"providers"`
}

// hours is the in-memory shape of one provider: hour (Unix/3600) → model → counters.
type hours map[int64]map[string]Counts

func hourOf(t time.Time) int64 { return t.Unix() / 3600 }

func floorHour(t time.Time) time.Time { return time.Unix(hourOf(t)*3600, 0).UTC() }

// monthOf is the UTC month an hour bucket belongs to.
func monthOf(h int64) string { return time.Unix(h*3600, 0).UTC().Format("2006-01") }

func (ix *Index) monthPath(provider, month string) string {
	return filepath.Join(ix.dir, provider+"-"+month+".json")
}

func (ix *Index) statePath() string { return filepath.Join(ix.dir, "state.json") }

// readState returns the saved per-provider state (empty when missing or unreadable).
func (ix *Index) readState() map[string]provState {
	b, err := os.ReadFile(ix.statePath())
	if err != nil {
		return map[string]provState{}
	}
	var d stateDoc
	if json.Unmarshal(b, &d) != nil || d.Providers == nil {
		return map[string]provState{}
	}
	return d.Providers
}

func (ix *Index) writeState(all map[string]provState) error {
	b, err := json.Marshal(stateDoc{V: 1, Providers: all})
	if err != nil {
		return err
	}
	return atomicfile.Write(ix.statePath(), b, 0o644)
}

// readMonth parses one data file. A missing file is an empty month; a damaged one is an error.
func (ix *Index) readMonth(provider, month string) (hours, error) {
	b, err := os.ReadFile(ix.monthPath(provider, month))
	if err != nil {
		if os.IsNotExist(err) {
			return hours{}, nil
		}
		return nil, err
	}
	var d monthDoc
	if err := json.Unmarshal(b, &d); err != nil || d.V != 1 || d.Provider != provider {
		return nil, fmt.Errorf("%s-%s.json is damaged", provider, month)
	}
	out := hours{}
	for hs, models := range d.Hours {
		h, err := strconv.ParseInt(hs, 10, 64)
		if err != nil {
			continue
		}
		m := map[string]Counts{}
		for name, c := range models {
			if mn, ok := cleanModel(name); ok {
				m[mn] = c.counts()
			}
		}
		if len(m) > 0 {
			out[h] = m
		}
	}
	return out, nil
}

// monthsOnDisk lists the months a provider has files for.
func (ix *Index) monthsOnDisk(provider string) []string {
	ents, _ := os.ReadDir(ix.dir)
	var out []string
	for _, e := range ents {
		name := e.Name()
		rest, ok := strings.CutPrefix(name, provider+"-")
		if !ok || !strings.HasSuffix(rest, ".json") {
			continue
		}
		m := strings.TrimSuffix(rest, ".json")
		if _, err := time.Parse("2006-01", m); err == nil {
			out = append(out, m)
		}
	}
	return out
}

// mergeMax folds src into dst taking the larger value of every field.
func mergeMax(dst, src hours) {
	for h, models := range src {
		if dst[h] == nil {
			dst[h] = map[string]Counts{}
		}
		for m, c := range models {
			dst[h][m] = maxCounts(dst[h][m], c)
		}
	}
}

// encodeMonth serialises the hours of one month (deterministically, so unchanged data
// produces identical bytes and no write).
func encodeMonth(provider, month string, data hours) []byte {
	d := monthDoc{V: 1, Provider: provider, Hours: map[string]map[string]cnt{}}
	for h, models := range data {
		if monthOf(h) != month {
			continue
		}
		m := map[string]cnt{}
		for name, c := range models {
			m[name] = toCnt(c)
		}
		d.Hours[strconv.FormatInt(h, 10)] = m
	}
	b, _ := json.Marshal(d)
	return b
}
