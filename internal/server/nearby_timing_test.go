package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/travel"
)

// "Who was really with me?" (v0.24.0) on ten years of made-up logs: 3,650
// days, two trips a day, nearby chat on each, 200 private chats spread
// over the years, and one stay with 25 people speaking. It times
// /api/travel/nearby and /api/travel/nearbychat for that stay, cold and
// warm. The logs take a while to read in, so it runs only when asked:
//
//	KEEPSAKE_TIMING=1 go test -run TestNearbyTenYears -v ./internal/server
func TestNearbyTenYears(t *testing.T) {
	if os.Getenv("KEEPSAKE_TIMING") == "" {
		t.Skip("set KEEPSAKE_TIMING=1 to time ten years of made-up logs")
	}
	logs := t.TempDir()
	av := filepath.Join(logs, "ivo_lark")
	os.MkdirAll(av, 0o755)
	rng := rand.New(rand.NewSource(24))
	name := func(i int) string { return fmt.Sprintf("Made%04d Upname", i) }
	stamp := func(at time.Time) string { return at.Local().Format("[2006/01/02 15:04:05]") }
	first := time.Date(2016, 12, 21, 0, 0, 0, 0, time.UTC)
	const days = 3650
	special := time.Date(2026, 6, 10, 18, 0, 0, 0, time.UTC)

	tp, _ := os.Create(filepath.Join(av, travel.FileName))
	tpw := bufio.NewWriter(tp)
	chat, _ := os.Create(filepath.Join(av, "chat.txt"))
	cw := bufio.NewWriter(chat)
	trips, nearLines := 0, 0
	for d := 0; d < days; d++ {
		for _, hour := range []int{8, 18} {
			at := first.AddDate(0, 0, d).Add(time.Duration(hour) * time.Hour)
			fmt.Fprintf(tpw, "{'date':d\"%s\",'global_pos':[r%d,r%d,r22],'slurl':'','title':'Spot %d, Region %d'}\n",
				at.Format(time.RFC3339), 256*(d%50)+64, 256*(hour)+64, d%7, d%50)
			trips++
			if at.Equal(special) {
				// 25 people: 5 with a private chat around then, 10 with
				// one at other times, 10 strangers.
				for i := 0; i < 25; i++ {
					who := name(i)
					if i >= 15 {
						who = name(5000 + i)
					}
					for j := 0; j <= i%4; j++ {
						fmt.Fprintf(cw, "%s  %s: hello %d\n", stamp(at.Add(time.Duration(i*60+j*7+30)*time.Second)), who, j)
						nearLines++
					}
				}
				continue
			}
			for j := 0; j < 8; j++ {
				fmt.Fprintf(cw, "%s  %s: chatter\n", stamp(at.Add(time.Duration(j*5+1)*time.Minute)), name(rng.Intn(1000)))
				nearLines++
			}
		}
	}
	tpw.Flush()
	tp.Close()
	cw.Flush()
	chat.Close()
	imLines := 0
	for i := 0; i < 200; i++ {
		var ts []time.Time
		for j := 0; j < 400; j++ {
			ts = append(ts, first.Add(time.Duration(rng.Int63n(int64(days*24*time.Hour)))))
		}
		if i < 5 {
			ts = append(ts, special.Add(time.Duration(-90+i*30)*time.Minute))
		}
		sort.Slice(ts, func(a, b int) bool { return ts[a].Before(ts[b]) })
		f, _ := os.Create(filepath.Join(av, name(i)+".txt"))
		w := bufio.NewWriter(f)
		for _, at := range ts {
			if i < 15 && i >= 5 && at.Sub(special).Abs() < 6*time.Hour {
				continue // the "other times" people: nothing near the stay
			}
			fmt.Fprintf(w, "%s  %s: private words\n", stamp(at), name(i))
			imLines++
		}
		w.Flush()
		f.Close()
	}

	start := time.Now()
	a, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	for deadline := time.Now().Add(10 * time.Minute); ; time.Sleep(50 * time.Millisecond) {
		if st, _ := a.Status(); !st.Running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("update did not finish")
		}
	}
	read := time.Since(start)
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	start = time.Now()
	w := s.do("GET", "/api/travel?limit=10&q="+url.QueryEscape("2026-06-10"), s.host(), true)
	var v struct{ Travel app.TravelView }
	json.Unmarshal(w.Body.Bytes(), &v)
	list := time.Since(start)
	key := ""
	all := 0
	for _, tr := range v.Travel.Trips {
		if tr.At == special.Format(time.RFC3339) {
			key = tr.Key
		}
	}
	all = v.Travel.All
	if key == "" {
		w = s.do("GET", "/api/travel?limit=20000", s.host(), true)
		json.Unmarshal(w.Body.Bytes(), &v)
		all = v.Travel.All
		for _, tr := range v.Travel.Trips {
			if tr.At == special.Format(time.RFC3339) {
				key = tr.Key
			}
		}
	}
	if key == "" {
		t.Fatal("the 25-speaker stay is not in the list")
	}
	q := "?key=" + url.QueryEscape(key)
	timed := func(path string) (time.Duration, []byte) {
		start := time.Now()
		w := s.do("GET", path+q, s.host(), true)
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return time.Since(start), w.Body.Bytes()
	}
	cold, body := timed("/api/travel/nearby")
	var nb struct{ Nearby []travel.Guess }
	json.Unmarshal(body, &nb)
	tiers := map[string]int{}
	for _, g := range nb.Nearby {
		tiers[g.Tier]++
	}
	var warm, chatWarm []time.Duration
	for i := 0; i < 20; i++ {
		d, _ := timed("/api/travel/nearby")
		warm = append(warm, d)
		d, _ = timed("/api/travel/nearbychat")
		chatWarm = append(chatWarm, d)
	}
	sort.Slice(warm, func(i, j int) bool { return warm[i] < warm[j] })
	sort.Slice(chatWarm, func(i, j int) bool { return chatWarm[i] < chatWarm[j] })
	t.Logf("made up: %d days, %d trips (%d in the list), %d nearby lines, 200 private chats with %d lines; read in %s; list %s",
		days, trips, all, nearLines, imLines, read.Round(time.Millisecond), list.Round(time.Millisecond))
	t.Logf("the stay: %d people (%d talked around then, %d chatted before, %d others)",
		len(nb.Nearby), tiers[travel.TierTalked], tiers[travel.TierKnown], tiers[travel.TierOther])
	t.Logf("/api/travel/nearby: cold %s, warm median %s, warm slowest %s", cold.Round(time.Microsecond), warm[len(warm)/2].Round(time.Microsecond), warm[len(warm)-1].Round(time.Microsecond))
	t.Logf("/api/travel/nearbychat: warm median %s, warm slowest %s", chatWarm[len(chatWarm)/2].Round(time.Microsecond), chatWarm[len(chatWarm)-1].Round(time.Microsecond))
	if len(nb.Nearby) != 25 || tiers[travel.TierTalked] != 5 || tiers[travel.TierKnown] != 10 || tiers[travel.TierOther] != 10 {
		t.Errorf("groups wrong: %v", tiers)
	}
	if warm[len(warm)/2] > 300*time.Millisecond {
		t.Errorf("warm median %s, want well under 300 ms", warm[len(warm)/2])
	}
}
