package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"canmon/internal/obd"
)

const vin = "WVWZZZAUZJW274913" // invented

// website is as much of the real one as the program needs.
type website struct {
	sync.Mutex
	answer   string // to a device that waits: "", "denied" or "expired"
	polls    int
	revision int64
	rows     map[string]map[string]any // by kind and id
	tokens   map[string]bool
	full     bool
	scans    [][]byte
	lastPath string
	page     int
	asked    [][]string // codes that were looked up
	makes    []string
	left     int // codes that still fit in the limit
}

func (w *website) ServeHTTP(res http.ResponseWriter, r *http.Request) {
	w.Lock()
	defer w.Unlock()
	reply := func(status int, v any) {
		res.WriteHeader(status)
		json.NewEncoder(res).Encode(v)
	}
	fail := func(status int, code string) {
		reply(status, map[string]string{"error": code, "message": "text of " + code})
	}
	path := r.URL.Path[len("/api/v1"):]
	switch path {
	case "/device/start":
		reply(200, map[string]any{"device_code": "d", "user_code": "BCDF-GHJK", "expires_in": 900, "interval": 5})
		return
	case "/device/token":
		if w.polls++; w.polls < 3 {
			fail(428, "pending")
		} else if w.answer != "" {
			fail(403, w.answer)
		} else {
			w.tokens["token-1"] = true
			reply(200, map[string]string{"token": "token-1", "email": "anna@example.com"})
		}
		return
	}
	token := r.Header.Get("Authorization")
	if len(token) < 7 || !w.tokens[token[7:]] {
		fail(401, "login")
		return
	}
	switch {
	case path == "/device":
		delete(w.tokens, token[7:])
		reply(200, nil)
	case path == "/scans" && r.Method == "POST":
		w.lastPath = r.URL.RawQuery
		if r.URL.Query().Get("car") == "gone" {
			fail(422, "unknown_car")
			return
		}
		var b bytes.Buffer
		b.ReadFrom(r.Body)
		w.scans = append(w.scans, b.Bytes())
		reply(201, map[string]any{"id": "s", "status": "received"})
	case path == "/sync" && r.Method == "GET":
		var since int64
		json.Unmarshal([]byte(r.URL.Query().Get("since")), &since)
		out := map[string][]any{"cars": {}, "events": {}, "settings": {}}
		last, n := since, 0
		for rev := since + 1; rev <= w.revision && n < w.page; rev++ {
			for kind, rows := range w.rows {
				for _, row := range rows {
					if row.(map[string]any)["revision"].(int64) == rev {
						out[kind] = append(out[kind], row)
						n++
					}
				}
			}
			last = rev
		}
		reply(200, map[string]any{"revision": last, "more": last < w.revision, "cars": out["cars"], "events": out["events"], "settings": out["settings"]})
	case path == "/sync":
		var in map[string][]map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		results := map[string]string{}
		for _, kind := range []string{"cars", "events", "settings"} {
			for _, x := range in[kind] {
				id := x["id"].(string)
				key := id
				if kind == "settings" {
					key += ":settings"
				}
				old, had := w.rows[kind][id].(map[string]any)
				switch {
				case w.full && kind == "cars":
					results[key] = "full"
				case kind == "events" && had && x["deleted"] != true:
					results[key] = "exists"
				case had && !when(x).After(when(old)):
					results[key] = "older"
				default:
					w.put(kind, x)
					results[key] = "saved"
				}
			}
		}
		reply(200, map[string]any{"revision": w.revision, "results": results})
	case path == "/codes" && r.Method == "POST":
		var in struct {
			Make  string
			Codes []string
		}
		json.NewDecoder(r.Body).Decode(&in)
		w.asked, w.makes = append(w.asked, in.Codes), append(w.makes, in.Make)
		if w.left == 0 {
			fail(429, "too_many")
			return
		}
		out, limited := map[string]string{}, ""
		for _, c := range in.Codes {
			if w.left == 0 {
				limited = "limit of today"
				break
			}
			w.left--
			out[c] = map[string]string{"P0300": "Misfires"}[c]
		}
		reply(200, map[string]any{"codes": out, "limited": limited})
	default:
		fail(404, "not_found")
	}
}

// when compares as a time, not as text: "12.67Z" is before "12.675Z".
func when(x map[string]any) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, x["updated_at"].(string))
	return t
}

func (w *website) put(kind string, x map[string]any) {
	w.revision++
	x["revision"] = w.revision
	w.rows[kind][x["id"].(string)] = x
}

func setup(t *testing.T) (*website, *httptest.Server, func() *Account) {
	pause = time.Millisecond
	w := &website{rows: map[string]map[string]any{"cars": {}, "events": {}, "settings": {}}, tokens: map[string]bool{}, page: 500}
	s := httptest.NewServer(w)
	t.Cleanup(s.Close)
	return w, s, func() *Account { return Open(filepath.Join(t.TempDir(), "x", "account.dat"), s.URL) }
}

func login(t *testing.T, a *Account) {
	t.Helper()
	shown := Code{}
	if err := a.Login(context.Background(), "Laptop", func(c Code) { shown = c }); err != nil {
		t.Fatal(err)
	}
	if shown.Code != "BCDF-GHJK" || shown.URL != a.api.server+"/device?code=BCDF-GHJK" {
		t.Errorf("%+v", shown)
	}
}

func doSync(t *testing.T, a *Account) {
	t.Helper()
	if err := a.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
}

var golf = obd.Car{Maker: "Volkswagen", Model: "Golf 7", Year: 2018}

func TestLogin(t *testing.T) {
	w, s, open := setup(t)
	a := open()
	if err := a.Sync(context.Background()); err != ErrLogin {
		t.Errorf("sync without login: %v", err)
	}
	for answer, want := range map[string]error{"denied": ErrRefused, "expired": ErrExpired} {
		w.answer, w.polls = answer, 0
		if err := a.Login(context.Background(), "x", func(Code) {}); err != want {
			t.Errorf("%s: %v", answer, err)
		}
	}
	w.answer, w.polls = "", -1000000
	time.AfterFunc(20*time.Millisecond, a.CancelLogin)
	if err := a.Login(context.Background(), "x", func(Code) {}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel: %v", err)
	}
	w.polls = 0
	login(t, a)
	if err := a.SaveCar(vin, "My Golf", golf); err != nil {
		t.Fatal(err)
	}
	// The file on disk tells nothing, and a new start reads it back.
	b, err := os.ReadFile(a.path)
	if err != nil || bytes.Contains(b, []byte("token-1")) || bytes.Contains(b, []byte("274913")) || bytes.Contains(b, []byte("anna")) {
		t.Errorf("readable on disk (%v)", err)
	}
	again := Open(a.path, s.URL)
	if st := again.Status(vin, true); !st.LoggedIn || st.Email != "anna@example.com" || len(st.Cars) != 1 || st.Current == "" || st.Waiting != 1 {
		t.Errorf("%+v", st)
	}
	os.WriteFile(a.path, []byte("damaged"), 0o600)
	if st := Open(a.path, s.URL).Status("", false); st.LoggedIn {
		t.Error("reads a damaged file")
	}
	if err := again.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := again.Status(vin, true); st.LoggedIn || len(st.Cars) != 0 || w.tokens["token-1"] {
		t.Errorf("after logging out: %+v", st)
	}
	if _, err := os.Stat(a.path); !os.IsNotExist(err) {
		t.Error("the file is still there")
	}
}

func TestCarsAndHistory(t *testing.T) {
	w, _, open := setup(t)
	a := open()
	login(t, a)
	if err := a.SaveCar("", "", golf); err != errNoVIN {
		t.Errorf("without VIN: %v", err)
	}
	report := obd.FaultReport{Faults: []obd.Fault{{Unit: "Engine", Code: "P0300", Kind: "Stored", Text: "Misfires"}}, Clean: []string{"Airbag"}}
	if added, _ := a.AddFaults(vin, report, ""); added {
		t.Error("history of a car that is not saved")
	}
	a.SaveCar(vin, " My Golf ", golf)
	a.SaveCar(vin, "Twice", golf)
	for i, want := range []bool{true, false} {
		if added, err := a.AddFaults(vin, report, ""); added != want || err != nil {
			t.Errorf("reading %d: %v %v", i, added, err)
		}
	}
	report.Faults[0].Text = "Several cylinders misfire"
	if added, _ := a.AddFaults(vin, report, ""); added {
		t.Error("another description is not another fault")
	}
	if added, _ := a.AddFaults(vin, obd.FaultReport{Clean: []string{"Engine", "Airbag"}}, ""); !added {
		t.Error("other faults are something new")
	}
	a.SetSettings(vin, json.RawMessage(`{"values":["01:0C"]}`))
	a.SetSettings(vin, json.RawMessage(`{"values":["01:0D"]}`))
	doSync(t, a)
	if len(w.rows["cars"]) != 1 || len(w.rows["events"]) != 2 || len(w.rows["settings"]) != 1 {
		t.Errorf("%+v", w.rows)
	}
	for _, x := range w.rows["cars"] {
		if c := x.(map[string]any); c["name"] != "My Golf" || c["vin"] != vin || c["make"] != "Volkswagen" {
			t.Errorf("%+v", c)
		}
	}
	if st := a.Status(vin, true); st.Waiting != 0 || st.Synced == 0 || st.Cars[0].Waiting {
		t.Errorf("%+v", st)
	}

	// Another laptop gets the car and the choices, in small pages.
	w.page, w.polls = 1, 0
	b := open()
	login(t, b)
	doSync(t, b)
	if st := b.Status(vin, true); len(st.Cars) != 1 || st.Current == "" || string(b.Settings(vin)) != `{"values":["01:0D"]}` {
		t.Errorf("%+v %s", st, b.Settings(vin))
	}
	// Both change the choices; the last one wins on both.
	a.SetSettings(vin, json.RawMessage(`{"values":["a"]}`))
	time.Sleep(5 * time.Millisecond)
	b.SetSettings(vin, json.RawMessage(`{"values":["b"]}`))
	doSync(t, b)
	doSync(t, a)
	doSync(t, b)
	if x, y := string(a.Settings(vin)), string(b.Settings(vin)); x != `{"values":["b"]}` || x != y {
		t.Errorf("%s and %s", x, y)
	}
	// Deleted on the website: gone everywhere, with what still waited.
	a.AddFaults(vin, obd.FaultReport{Clean: []string{"Engine"}}, "")
	w.Lock()
	for id := range w.rows["cars"] {
		w.put("cars", map[string]any{"id": id, "updated_at": "2030-01-01T00:00:00Z", "deleted": true})
	}
	w.Unlock()
	doSync(t, a)
	if st := a.Status(vin, true); len(st.Cars) != 0 || st.Waiting != 0 || !st.CanSave {
		t.Errorf("%+v", st)
	}
	if a.Settings(vin) != nil {
		t.Error("choices of a deleted car")
	}
}

func TestOffline(t *testing.T) {
	w, s, open := setup(t)
	a, b := open(), open()
	login(t, a)
	w.polls = 0
	login(t, b)
	// Both save the same car without internet.
	good := a.api.server
	a.api.server, b.api.server = "http://127.0.0.1:1", "http://127.0.0.1:1"
	for _, x := range []*Account{a, b} {
		x.SaveCar(vin, "Golf", golf)
		x.AddFaults(vin, obd.FaultReport{Clean: []string{"Engine"}}, "")
		x.SetSettings(vin, json.RawMessage(`{}`))
		if err := x.Sync(context.Background()); err != ErrOffline || x.Status("", false).Waiting != 3 {
			t.Errorf("offline: %v %+v", err, x.Status("", false))
		}
	}
	a.api.server, b.api.server = good, good
	doSync(t, a)
	doSync(t, b)
	doSync(t, a)
	if len(w.rows["cars"]) != 1 || len(w.rows["events"]) != 2 || len(w.rows["settings"]) != 1 || len(b.Status("", false).Cars) != 1 {
		t.Errorf("%d cars, %d events", len(w.rows["cars"]), len(w.rows["events"]))
	}
	for _, e := range w.rows["events"] {
		if w.rows["cars"][e.(map[string]any)["car"].(string)] == nil {
			t.Error("an event without its car")
		}
	}

	// The device is removed on the website: log in again, nothing is lost.
	a.AddFaults(vin, obd.FaultReport{Clean: []string{"Engine", "Gearbox"}}, "")
	w.Lock()
	w.tokens = map[string]bool{}
	w.polls = 0
	w.Unlock()
	if err := a.Sync(context.Background()); err != ErrLogin {
		t.Error(err)
	}
	if st := a.Status(vin, true); st.LoggedIn || st.Waiting != 1 || len(st.Cars) != 1 {
		t.Errorf("%+v", st)
	}
	login(t, a)
	doSync(t, a)
	if len(w.rows["events"]) != 3 {
		t.Errorf("%d events", len(w.rows["events"]))
	}
	// Somebody else logs in: nothing of Anna goes along.
	a.s.Email = "somebody@example.com"
	w.polls = 0
	login(t, a)
	if st := a.Status(vin, true); len(st.Cars) != 0 || a.s.Revision != 0 {
		t.Errorf("%+v", st)
	}
	s.Close()
}

func TestRefusedCar(t *testing.T) {
	w, _, open := setup(t)
	a := open()
	login(t, a)
	w.full = true
	a.SaveCar(vin, "", golf)
	if err := a.Sync(context.Background()); err == nil {
		t.Error("no word about a car that was not accepted")
	}
	if st := a.Status(vin, true); len(st.Cars) != 0 || st.Waiting != 0 {
		t.Errorf("%+v", st)
	}
}

func TestSendScan(t *testing.T) {
	w, _, open := setup(t)
	a := open()
	if _, err := a.SendScan(context.Background(), "", []byte("x")); err != ErrLogin {
		t.Error(err)
	}
	login(t, a)
	a.SaveCar(vin, "", golf)
	if _, err := a.SendScan(context.Background(), vin, []byte("one")); err != nil || w.lastPath != "" {
		t.Errorf("a car that the website does not know yet: %v %q", err, w.lastPath)
	}
	doSync(t, a)
	if s, err := a.SendScan(context.Background(), vin, []byte("two")); err != nil || s.Status != "received" || w.lastPath == "" {
		t.Errorf("%+v %v %q", s, err, w.lastPath)
	}
	x := a.s.Cars[a.Status(vin, true).Current]
	x.ID = "gone"
	a.s.Cars = map[string]car{"gone": x}
	if _, err := a.SendScan(context.Background(), vin, []byte("three")); err != nil || len(w.scans) != 3 || string(w.scans[2]) != "three" {
		t.Errorf("car deleted on the website: %v", err)
	}
}
