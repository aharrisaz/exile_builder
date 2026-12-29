package bot

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/gorilla/websocket"

	"github.com/aharrisaz/exile_builder/internal/builtin"
	"github.com/aharrisaz/exile_builder/internal/convert"
	"github.com/aharrisaz/exile_builder/internal/pack"
	"github.com/aharrisaz/exile_builder/internal/source"
)

var store *pack.Store

func TestMain(m *testing.M) {
	convert.ChildMain()
	root, err := os.MkdirTemp("", "exile-bot-")
	if err != nil {
		panic(err)
	}
	store = &pack.Store{Root: root, BuiltIn: builtin.Engine}
	if _, _, err := store.Current(); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(root)
	os.Exit(code)
}

func encode(xml string) string {
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	z.Write([]byte(xml))
	z.Close()
	return base64.URLEncoding.EncodeToString(b.Bytes())
}

func manyStages(n int) string {
	var specs strings.Builder
	for i := range n {
		fmt.Fprintf(&specs, `<Spec title="Act %d @everyone *x*" treeVersion="1_0" classId="6" ascendClassId="0" nodes=""/>`, i+1)
	}
	return `<?xml version="1.0" encoding="UTF-8"?><PathOfBuilding2><Build level="20" className="Warrior" ascendClassName="None" targetVersion="0_1"/><Tree activeSpec="1">` + specs.String() + `</Tree></PathOfBuilding2>`
}

type message struct {
	Path    string
	Payload struct {
		Type            int
		Content         string
		Embeds          []discordgo.MessageEmbed
		AllowedMentions *struct{ Parse []string } `json:"allowed_mentions"`
	}
	Files map[string]string
}

// fakeDiscord is a gateway and REST API that records what the bot sends.
type fakeDiscord struct {
	*httptest.Server
	events   chan string
	messages chan message
	commands chan string
}

func startFake(t *testing.T, token string) *fakeDiscord {
	f := &fakeDiscord{events: make(chan string, 20), messages: make(chan message, 20), commands: make(chan string, 1)}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ws/":
			c, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer c.Close()
			c.WriteMessage(1, []byte(`{"op":10,"d":{"heartbeat_interval":30000}}`))
			_, id, _ := c.ReadMessage()
			if !strings.Contains(string(id), `"Bot `+token+`"`) {
				c.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(4004, "Authentication failed."))
				return
			}
			c.WriteMessage(1, []byte(`{"op":0,"s":1,"t":"READY","d":{"v":9,"session_id":"s","user":{"id":"1"},"application":{"id":"42"},"guilds":[]}}`))
			go func() { // answer heartbeats
				for {
					if _, _, err := c.ReadMessage(); err != nil {
						return
					}
					f.events <- `{"op":11}`
				}
			}()
			for e := range f.events {
				if c.WriteMessage(1, []byte(e)) != nil {
					return
				}
			}
		case strings.HasSuffix(r.URL.Path, "/gateway"):
			fmt.Fprintf(w, `{"url":"ws%s/ws"}`, strings.TrimPrefix(f.URL, "http"))
		case strings.HasSuffix(r.URL.Path, "/applications/42/commands"):
			b, _ := io.ReadAll(r.Body)
			f.commands <- string(b)
			w.Write([]byte("[]"))
		case strings.HasPrefix(r.URL.Path, "/attachments/"):
			w.Write([]byte("\ufeff" + encode(manyStages(12)) + "\r\n"))
		case strings.HasSuffix(r.URL.Path, "/raw"):
			w.Write([]byte(pobbin[strings.Split(r.URL.Path, "/")[1]]))
		default:
			m := message{Path: r.Method + " " + r.URL.Path, Files: map[string]string{}}
			body := []byte{}
			if r.ParseMultipartForm(32<<20) == nil {
				body = []byte(r.FormValue("payload_json"))
				for _, hs := range r.MultipartForm.File {
					for _, h := range hs {
						o, _ := h.Open()
						b, _ := io.ReadAll(o)
						m.Files[h.Filename] = string(b)
					}
				}
			} else {
				body, _ = io.ReadAll(r.Body)
			}
			if err := json.Unmarshal(body, &m.Payload); err != nil {
				t.Errorf("%s: %v in %s", m.Path, err, body)
			}
			f.messages <- m
			w.Write([]byte("{}"))
		}
	}))
	return f
}

var pobbin = map[string]string{}

// redirect sends every request to the fake, whatever host it was for.
type redirect string

func (d redirect) RoundTrip(r *http.Request) (*http.Response, error) {
	to, _ := url.Parse(string(d))
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = to.Scheme, to.Host
	return http.DefaultTransport.RoundTrip(r)
}

func connect(t *testing.T, f *fakeDiscord, token string) (string, error) {
	s, _ := discordgo.New("Bot " + token)
	client := &http.Client{Transport: redirect(f.URL), Timeout: time.Minute}
	s.Client = client
	b := &Bot{Store: store, Client: client, Fetcher: &source.Fetcher{BaseURL: f.URL, Client: http.DefaultClient}}
	invite, err := b.Start(s)
	t.Cleanup(func() { s.Close(); f.CloseClientConnections() })
	return invite, err
}

func (f *fakeDiscord) build(options string) {
	f.events <- `{"op":0,"s":2,"t":"INTERACTION_CREATE","d":{"id":"7","application_id":"42","type":2,"token":"tok","guild_id":"9","channel_id":"8","member":{"user":{"id":"5"}},
"data":{"id":"3","name":"build","type":1,"options":[` + strings.ReplaceAll(options, "\n", "") + `],
"resolved":{"attachments":{"66":{"id":"66","filename":"code.txt","size":500,"url":"https://cdn.discordapp.com/attachments/code.txt"},"67":{"id":"67","filename":"x","size":5,"url":"https://evil.example/x"}}}}}}`
}

func (f *fakeDiscord) next(t *testing.T) message {
	t.Helper()
	select {
	case m := <-f.messages:
		if !strings.HasSuffix(m.Path, "/callback") && (m.Payload.AllowedMentions == nil || len(m.Payload.AllowedMentions.Parse) != 0) {
			t.Errorf("%s could ping people", m.Path)
		}
		return m
	case <-time.After(50 * time.Second):
		t.Fatal("the bot sent nothing")
		panic("")
	}
}

func TestBuildCommand(t *testing.T) {
	pobbin["abc"] = encode(strings.Replace(manyStages(1), `title="Act 1 @everyone *x*" `, "", 1))
	real, _ := os.ReadFile(filepath.Join("..", "..", "testdata", "local", "six_stages.xml"))
	pobbin["six"] = encode(string(real))
	f := startFake(t, "good")
	invite, err := connect(t, f, "good")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(invite, "client_id=42&") {
		t.Error(invite)
	}
	if c := <-f.commands; !strings.Contains(c, `"name":"build"`) || !strings.Contains(c, `"contexts":[0]`) {
		t.Error(c)
	}
	start := func(options string) message {
		t.Helper()
		f.build(options)
		if m := f.next(t); !strings.HasSuffix(m.Path, "/callback") || m.Payload.Type != 5 {
			t.Fatalf("first answer was %+v", m)
		}
		return f.next(t)
	}
	const link, file = `{"name":"link","type":3,"value":"%s"}`, `{"name":"file","type":11,"value":"%s"}`

	m := start(fmt.Sprintf(link, "https://pobb.in/abc") + `,{"name":"name","type":3,"value":"My build"}`)
	if len(m.Files) != 1 || len(m.Payload.Embeds) != 1 || !strings.Contains(m.Payload.Embeds[0].Description, "BuildPlanner") {
		t.Errorf("%+v", m)
	}
	for n, body := range m.Files {
		if n != "My build.build" || !strings.Contains(body, `"name": "My build"`) || !strings.Contains(body, "From pobb.in/abc.") {
			t.Errorf("%s: %.300s", n, body)
		}
	}

	m = start(fmt.Sprintf(file, "66")) // 12 stages: 10 files, then 2 more
	more := f.next(t)
	if len(m.Files) != 10 || len(more.Files) != 2 || !strings.HasPrefix(more.Path, "POST ") {
		t.Errorf("%d then %d files", len(m.Files), len(more.Files))
	}
	if d := m.Payload.Embeds[0].Description; !strings.Contains(d, `\*x\*`) {
		t.Error(d)
	}

	if real != nil {
		m = start(fmt.Sprintf(link, "pobb.in/six"))
		if len(m.Files) != 6 {
			t.Errorf("%d files", len(m.Files))
		}
		t.Log(m.Payload.Embeds[0].Title, "\n", m.Payload.Embeds[0].Description)
	}

	for options, want := range map[string]string{
		``: "Give me one",
		fmt.Sprintf(link, "pobb.in/abc") + "," + fmt.Sprintf(file, "66"): "Give me one",
		fmt.Sprintf(link, "https://example.com/x"):                       "Only pobb.in",
		fmt.Sprintf(file, "67"):                                          "Couldn't read that file",
	} {
		if m := start(options); !strings.Contains(m.Payload.Content, want) || len(m.Files) != 0 {
			t.Errorf("%s: %+v", options, m)
		}
	}
}

func TestWrongToken(t *testing.T) {
	f := startFake(t, "good")
	if _, err := connect(t, f, "bad"); !websocket.IsCloseError(err, 4004) {
		t.Errorf("%v", err)
	}
}

func TestTokenFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token")
	if err := SaveToken(p, "secret-value"); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(p); bytes.Contains(raw, []byte("secret")) {
		t.Error("stored in plain text")
	}
	if got, err := LoadToken(p); err != nil || got != "secret-value" {
		t.Error(got, err)
	}
}
