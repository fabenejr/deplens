package aiconfig

// The steps of signing in and out, shared by `deplens auth` and the web UI
// (ADR-0021).

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/fabenejr/deplens/internal/ai"
)

// LoginTimeout is how long a browser sign-in is waited for.
const LoginTimeout = 5 * time.Minute

// revokeTimeout bounds telling OpenAI that a session ended.
const revokeTimeout = 20 * time.Second

// Connect validates a provider's settings, saves them and makes it the
// default; nothing is saved when they are not usable. With keepKey, an empty
// key means "the one already saved", which happens only for the server that
// key was saved for. It returns the provider and where the key is.
func (s *Store) Connect(set ai.Settings, keepKey bool) (ai.Provider, string, error) {
	spec, err := ai.Lookup(set.Provider)
	if err != nil {
		return nil, "", err
	}
	if set.BaseURL != "" && !spec.CustomURL {
		return nil, "", errors.New("a server URL is only for ollama and compatible")
	}
	c, err := s.Load()
	if err != nil {
		return nil, "", err
	}
	saved := c.Providers[spec.ID]
	keep := keepKey && set.Key == "" && saved.KeyStore != "" && set.BaseURL == saved.BaseURL
	if spec.ID == ai.ChatGPTID {
		if !keep {
			return nil, "", errors.New("chatgpt takes no key; sign in through the browser first")
		}
		set.Tokens = noToken{}
	} else if keep {
		if set.Key, err = s.savedKey(spec.ID, saved.KeyStore); err != nil {
			return nil, "", err
		}
	}
	if set.Key == "" && !spec.KeyOptional && spec.ID != ai.ChatGPTID {
		return nil, "", errors.New("no key given; nothing was saved")
	}
	p, err := ai.New(set)
	if err != nil {
		return nil, "", err
	}
	if !keep {
		where, err := s.Login(set)
		return p, where, err
	}
	saved.Model = set.Model
	c.Providers[spec.ID] = saved
	c.Provider = spec.ID
	return p, saved.KeyStore, s.save(c)
}

// ChatGPTSignIn is a finished browser sign-in that is not saved yet.
type ChatGPTSignIn struct {
	Tokens ChatGPTTokens
	Model  string
	// Models lists what the account offers; empty when a model was given.
	Models []string
}

// SignInChatGPT signs in through the browser and picks the model: the given
// one, or the first the account lists. Save it with LoginChatGPT.
func SignInChatGPT(ctx context.Context, flow *ChatGPT, id ChatGPTIdentity, model string) (ChatGPTSignIn, error) {
	var out ChatGPTSignIn
	tokens, err := flow.SignIn(ctx, id.ClientID, id.HostID)
	if err != nil {
		return out, err
	}
	out.Tokens, out.Model = tokens, model
	if out.Model == "" {
		if out.Models, err = flow.Models(ctx, tokens.Access); err != nil {
			return out, fmt.Errorf("listing the models of your account: %w; sign in again and name a model", err)
		}
		if len(out.Models) == 0 {
			return out, errors.New("your account lists no models; sign in again and name a model")
		}
		out.Model = out.Models[0]
	}
	_, err = ai.New(ai.Settings{Provider: ai.ChatGPTID, Model: out.Model, Tokens: noToken{}})
	return out, err
}

// noToken lets a model name be validated before anything is saved.
type noToken struct{}

func (noToken) Token(context.Context) (string, error) { return "", ai.ErrNoKey }

// SignOut forgets a provider and deletes its saved key, ending a ChatGPT
// session on OpenAI's side first. unconfirmed says why OpenAI did not
// confirm that; the provider is forgotten either way.
func (s *Store) SignOut(ctx context.Context, id string, flow *ChatGPT) (unconfirmed, err error) {
	if id == ai.ChatGPTID {
		ctx, cancel := context.WithTimeout(ctx, revokeTimeout)
		defer cancel()
		// A refresh running now must not save its token after this.
		unlock, lerr := s.lock(ctx, chatGPTLock)
		if lerr != nil {
			return nil, lerr
		}
		defer unlock()
		unconfirmed = s.RevokeChatGPT(ctx, flow)
	}
	return unconfirmed, s.Logout(id)
}

// Check sends one tiny real request, to see that a provider answers.
func Check(ctx context.Context, p ai.Provider) error {
	_, err := p.Generate(ctx, ai.Request{
		System: "You answer in JSON.",
		Prompt: `Reply with {"answer": "ok"}.`,
		Schema: map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"answer": map[string]any{"type": "string"}},
			"required":             []string{"answer"},
			"additionalProperties": false,
		},
	})
	return err
}
