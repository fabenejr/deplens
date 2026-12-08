package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/fabenejr/deplens/internal/ai"
	"github.com/fabenejr/deplens/internal/aiconfig"
)

const authUsage = `usage:
  deplens auth login [provider]    choose a provider and save its key
  deplens auth status              which provider and model are used, and where the key is
  deplens auth use <provider>      switch to another provider
  deplens auth logout <provider>   forget a provider and delete its saved key
  deplens auth test                one tiny real request, to check the setup

providers: gemini, anthropic, openai, chatgpt, openrouter, ollama, compatible

chatgpt signs in through the browser and uses your ChatGPT plan, with no key.
openrouter also signs in through the browser. gemini and openai open the page where
you create a key and read it without showing it. anthropic takes a key, or
uses the browser sign-in of Anthropic's own CLI (ant auth login). ollama runs
models on your machine. compatible is any server that speaks the OpenAI API.

flags:
  -model string      model to use (login, use, test)
  -base-url string   server URL (ollama, compatible)
  -provider string   provider to check (test)
  -paste             openrouter: paste a key instead of signing in
  -no-open           print links instead of opening the browser
  -new-account       chatgpt: register again, to sign in with another account

Keys are kept in your system's keychain. Environment variables win over saved
settings: GEMINI_API_KEY, ANTHROPIC_API_KEY, OPENAI_API_KEY, OPENROUTER_API_KEY,
DEPLENS_AI_API_KEY, DEPLENS_AI_PROVIDER, DEPLENS_AI_MODEL, DEPLENS_AI_BASE_URL.
`

// Replaced in tests.
var (
	authInput io.Reader = os.Stdin
	openURL             = openBrowser
)

// loginTimeout is how long the browser sign-in is waited for.
const loginTimeout = 5 * time.Minute

type authCmd struct {
	out, errw io.Writer
	in        *bufio.Reader
	store     *aiconfig.Store

	provider, model, baseURL string
	paste, noOpen            bool
	newAccount               bool
}

func runAuth(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("auth", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, authUsage) }
	a := &authCmd{out: stdout, errw: stderr, in: bufio.NewReader(authInput)}
	fs.StringVar(&a.provider, "provider", "", "provider")
	fs.StringVar(&a.model, "model", "", "model")
	fs.StringVar(&a.baseURL, "base-url", "", "server URL")
	fs.BoolVar(&a.paste, "paste", false, "paste a key")
	fs.BoolVar(&a.noOpen, "no-open", false, "do not open the browser")
	fs.BoolVar(&a.newAccount, "new-account", false, "chatgpt: register again")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	store, err := aiconfig.Default()
	if err != nil {
		return a.fail(err)
	}
	a.store = store
	cmd, arg := fs.Arg(0), fs.Arg(1)
	if cmd == "" {
		cmd = "status"
	}
	switch {
	case cmd == "login" && fs.NArg() <= 2:
		return a.login(arg)
	case cmd == "status" && fs.NArg() <= 1:
		return a.status()
	case cmd == "use" && fs.NArg() == 2:
		if err := a.store.Use(arg, a.model); err != nil {
			return a.fail(err)
		}
		return a.status()
	case cmd == "logout" && fs.NArg() == 2:
		if arg == ai.ChatGPTID {
			a.revoke()
		}
		if err := a.store.Logout(arg); err != nil {
			return a.fail(err)
		}
		fmt.Fprintf(a.out, "forgot %s and deleted its saved key\n", arg)
		return exitOK
	case cmd == "test" && fs.NArg() == 1:
		return a.test()
	}
	fmt.Fprint(stderr, authUsage)
	return exitUsage
}

func (a *authCmd) fail(err error) int {
	fmt.Fprintf(a.errw, "deplens: %v\n", err)
	return exitProblems
}

func (a *authCmd) ask(prompt string) string {
	fmt.Fprint(a.out, prompt)
	line, _ := a.in.ReadString('\n') // an empty answer is handled by the caller
	return strings.TrimSpace(line)
}

// askSecret reads a key without showing it when typed in a terminal.
func (a *authCmd) askSecret(prompt string) (string, error) {
	f, ok := authInput.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return a.ask(prompt), nil
	}
	fmt.Fprint(a.out, prompt)
	b, err := term.ReadPassword(int(f.Fd()))
	fmt.Fprintln(a.out)
	return strings.TrimSpace(string(b)), err
}

func (a *authCmd) show(url string) {
	fmt.Fprintf(a.out, "  %s\n", url)
	if a.noOpen {
		return
	}
	if err := openURL(url); err != nil {
		fmt.Fprintf(a.out, "(could not open the browser: %v)\n", err)
	}
}

func (a *authCmd) pick() string {
	specs := ai.Specs()
	for i, s := range specs {
		fmt.Fprintf(a.out, "  %d) %-11s %s\n", i+1, s.ID, s.Label)
	}
	answer := a.ask("Provider (number or name): ")
	if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(specs) {
		return specs[n-1].ID
	}
	return answer
}

func (a *authCmd) login(id string) int {
	if id == "" {
		id = a.pick()
	}
	spec, err := ai.Lookup(id)
	if err != nil {
		return a.fail(err)
	}
	if id == ai.ChatGPTID {
		return a.loginChatGPT()
	}
	set := ai.Settings{Provider: id, Model: a.model, BaseURL: a.baseURL}
	if a.baseURL != "" && !spec.CustomURL {
		return a.fail(fmt.Errorf("-base-url is only for ollama and compatible"))
	}
	if spec.CustomURL && set.BaseURL == "" && spec.BaseURL == "" {
		set.BaseURL = a.ask("Server URL (for example https://host/v1): ")
	}
	if set.Model == "" && spec.DefaultModel == "" {
		set.Model = a.ask("Model name: ")
	}

	switch {
	case id == ai.OpenRouterID && !a.paste:
		fmt.Fprintln(a.out, "Sign in to OpenRouter in the browser and approve deplens:")
		interrupted, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		ctx, cancel := context.WithTimeout(interrupted, loginTimeout)
		defer cancel()
		set.Key, err = aiconfig.NewOpenRouter(a.show).Login(ctx)
	case id == ai.AnthropicID:
		fmt.Fprintf(a.out, "Create a key at %s\n", spec.KeyURL)
		set.Key, err = a.askSecret("Paste the key, or press Enter to use `ant auth login`: ")
	case id == ai.OllamaID:
	case id == ai.CompatibleID:
		set.Key, err = a.askSecret("Key (Enter if the server needs none): ")
	default:
		fmt.Fprintln(a.out, "Create a key on this page:")
		a.show(spec.KeyURL)
		set.Key, err = a.askSecret("Paste the key: ")
	}
	if err != nil {
		return a.fail(err)
	}
	if set.Key == "" && !spec.KeyOptional {
		return a.fail(fmt.Errorf("no key given; nothing was saved"))
	}
	p, err := ai.New(set) // validate before saving
	if err != nil {
		return a.fail(err)
	}
	where, err := a.store.Login(set)
	if err != nil {
		return a.fail(err)
	}
	fmt.Fprintf(a.out, "\nusing %s with model %s\n", p.Name(), p.Model())
	switch where {
	case aiconfig.InKeyring:
		fmt.Fprintln(a.out, "key saved in your system's keychain")
	case aiconfig.InFile:
		fmt.Fprintf(a.out, "warning: no keychain is available; the key is saved unencrypted in %s, readable by your user\n", a.store.Dir)
	}
	if id == ai.AnthropicID && set.Key == "" {
		fmt.Fprint(a.out, `
To sign in through the browser (a Claude Console account, separate from claude.ai):
  ant auth login
If you use Claude Code and it warns that its own /login is expiring or has ended,
run /login first, or it may switch to this sign-in and bill your Console account.
`)
	}
	// Say so when the environment will win over what was just saved.
	if ch, err := a.store.Resolve("", ""); err == nil {
		switch {
		case ch.Settings.Provider != id:
			fmt.Fprintf(a.out, "note: %s is set, so %s will be used instead\n", aiconfig.EnvProvider, ch.Settings.Provider)
		case set.Key != "" && ch.KeyFrom != where:
			fmt.Fprintf(a.out, "note: %s is set in your environment and wins over the saved key\n", ch.KeyFrom)
		}
	}
	fmt.Fprintln(a.out, "check it with: deplens auth test")
	return exitOK
}

func (a *authCmd) status() int {
	cfg, err := a.store.Load()
	if err != nil {
		return a.fail(err)
	}
	ch, err := a.store.Resolve("", "")
	if errors.Is(err, ai.ErrNoKey) {
		fmt.Fprintln(a.out, "no AI provider is configured; run: deplens auth login")
		return exitOK
	}
	if err != nil {
		return a.fail(err)
	}
	if p, err := ai.New(ch.Settings); err != nil {
		fmt.Fprintf(a.out, "%s is selected but not usable: %v\n", ch.Settings.Provider, err)
	} else {
		key := "from " + ch.KeyFrom
		switch {
		case ch.KeyFrom == aiconfig.InKeyring:
			key = "saved in the keychain"
		case ch.KeyFrom == aiconfig.InFile:
			key = "saved in a file in " + a.store.Dir
		case ch.KeyFrom == "" && ch.Settings.Provider == ai.AnthropicID:
			key = "none saved (uses the `ant auth login` sign-in)"
		case ch.KeyFrom == "":
			key = "none"
		}
		if ch.Settings.Provider == ai.ChatGPTID {
			key = "none; signed in to ChatGPT (" + ch.KeyFrom + ")"
		}
		fmt.Fprintf(a.out, "provider: %s\nmodel:    %s\nkey:      %s\n", p.Name(), p.Model(), key)
		if ch.Settings.Provider == ai.ChatGPTID {
			fmt.Fprintf(a.out, "Using ChatGPT plan. Manage usage: %s\n", ai.ChatGPTUsageURL)
		}
	}
	for _, s := range ai.Specs() {
		if _, ok := cfg.Providers[s.ID]; ok && s.ID != ch.Settings.Provider {
			fmt.Fprintf(a.out, "also saved: %s (deplens auth use %s)\n", s.ID, s.ID)
		}
	}
	return exitOK
}

func (a *authCmd) test() int {
	p, err := a.store.Provider(a.provider, a.model)
	if err != nil {
		return a.fail(err)
	}
	fmt.Fprintf(a.out, "sending a tiny request to %s (%s); it uses your account\n", p.Name(), p.Model())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	_, err = p.Generate(ctx, ai.Request{
		System: "You answer in JSON.",
		Prompt: `Reply with {"answer": "ok"}.`,
		Schema: map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"answer": map[string]any{"type": "string"}},
			"required":             []string{"answer"},
			"additionalProperties": false,
		},
	})
	if err != nil {
		return a.fail(err)
	}
	fmt.Fprintln(a.out, "ok: the provider answered")
	return exitOK
}

// aiProvider returns the configured provider, or nil without an error when
// the user configured none.
func aiProvider(id, model string) (ai.Provider, error) {
	store, err := aiconfig.Default()
	if err != nil {
		return nil, err
	}
	ch, err := store.Resolve(id, model)
	if errors.Is(err, ai.ErrNoKey) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ai.New(ch.Settings)
}

// newChatGPT is replaced in tests.
var newChatGPT = aiconfig.NewChatGPT

func (a *authCmd) loginChatGPT() int {
	if a.baseURL != "" {
		return a.fail(fmt.Errorf("-base-url is only for ollama and compatible"))
	}
	id, err := a.store.ChatGPTIdentity(a.newAccount)
	if err != nil {
		return a.fail(err)
	}
	interrupted, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(interrupted, loginTimeout)
	defer cancel()
	fmt.Fprintln(a.out, "Continue with ChatGPT in the browser:")
	flow := newChatGPT(a.show)
	tokens, err := flow.SignIn(ctx, id.ClientID, id.HostID)
	if err != nil {
		return a.fail(err)
	}
	model := a.model
	if model == "" {
		models, err := flow.Models(ctx, tokens.Access)
		if err != nil {
			return a.fail(fmt.Errorf("listing the models of your account: %w; sign in again with -model", err))
		}
		if len(models) == 0 {
			return a.fail(errors.New("your account lists no models; sign in again with -model"))
		}
		model = models[0]
		fmt.Fprintf(a.out, "models of your account: %s\n", strings.Join(models, ", "))
	}
	if _, err := ai.New(ai.Settings{Provider: ai.ChatGPTID, Model: model, Tokens: noToken{}}); err != nil {
		return a.fail(err)
	}
	where, err := a.store.LoginChatGPT(tokens, model)
	if err != nil {
		return a.fail(err)
	}
	fmt.Fprintf(a.out, "\nusing chatgpt with model %s (change it with: deplens auth use chatgpt -model <name>)\n", model)
	if where == aiconfig.InFile {
		fmt.Fprintf(a.out, "warning: the sign-in could not go in a keychain; it is saved unencrypted in %s, readable by your user\n", a.store.Dir)
	}
	fmt.Fprintf(a.out, "You're using your ChatGPT plan: eligible usage in deplens counts against it.\nManage usage: %s\n", ai.ChatGPTUsageURL)
	return exitOK
}

// noToken lets a model name be validated before anything is saved.
type noToken struct{}

func (noToken) Token(context.Context) (string, error) { return "", ai.ErrNoKey }

// revoke ends the ChatGPT session before it is forgotten.
func (a *authCmd) revoke() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.store.RevokeChatGPT(ctx, newChatGPT(nil)); err != nil {
		fmt.Fprintf(a.out, "warning: OpenAI did not confirm the sign-out (%v); you can disconnect deplens in ChatGPT's settings\n", err)
	}
}
