package telegram

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/mymmrac/telego"
)

type fakeLanguageStore struct {
	mu    sync.Mutex
	saved map[int64]string
	err   error
}

func (f *fakeLanguageStore) UserLanguage(_ context.Context, userID int64) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", false, f.err
	}
	code, ok := f.saved[userID]
	return code, ok, nil
}

func (f *fakeLanguageStore) SetUserLanguage(_ context.Context, userID int64, language string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	if f.saved == nil {
		f.saved = map[int64]string{}
	}
	f.saved[userID] = language
	return nil
}

func newLanguageHandlers(api *mockBotAPI, store LanguageStore) (*CommandHandler, *CallbackHandler) {
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(100, 10, time.Now, nil)
	cmd := NewCommandHandler(api, svc, renderer, tokens, "unokamikaze", nil)
	cb := NewCallbackHandler(api, svc, renderer, tokens, nil)
	cb.botUsername = "unokamikaze"
	cache := &sync.Map{}
	cmd.languages, cb.languages = store, store
	cmd.langCache, cb.langCache = cache, cache
	cb.startSender = cmd.sendStart
	return cmd, cb
}

func privateStart(cmd *CommandHandler, user *telego.User) {
	cmd.HandleMessage(context.Background(), &telego.Message{
		MessageID: 1,
		Chat:      telego.Chat{ID: user.ID, Type: "private"},
		From:      user,
		Text:      "/start",
	})
}

func TestPrivateStartRichWithPhotoAndButtons(t *testing.T) {
	for _, tc := range []struct {
		languageCode string
		wantTitle    string
		wantButton   string
	}{
		{"pt-br", "Bem-vindo ao UnoKamikaze", "Adicionar a um grupo"},
		{"en", "Welcome to UnoKamikaze", "Add to a group"},
		{"es", "Bienvenido a UnoKamikaze", "Añadir a un grupo"},
		{"ru", "Добро пожаловать в UnoKamikaze", "Добавить в группу"},
		{"de", "Welcome to UnoKamikaze", "Add to a group"}, // unsupported -> English
		{"", "Welcome to UnoKamikaze", "Add to a group"},   // undetected -> English
	} {
		api := newMockBotAPI()
		cmd, _ := newLanguageHandlers(api, &fakeLanguageStore{})
		privateStart(cmd, &telego.User{ID: 7, FirstName: "Ana", LanguageCode: tc.languageCode})

		if len(api.SentRichMessages) != 1 || len(api.SentMessages) != 0 {
			t.Fatalf("%q: rich=%d text=%d", tc.languageCode, len(api.SentRichMessages), len(api.SentMessages))
		}
		rich := api.SentRichMessages[0]
		if !strings.Contains(rich.RichMessage.HTML, `tg://photo?id=thumb`) ||
			!strings.Contains(rich.RichMessage.HTML, tc.wantTitle) {
			t.Fatalf("%q: unexpected rich start: %s", tc.languageCode, rich.RichMessage.HTML)
		}
		if len(rich.RichMessage.Media) != 1 || rich.RichMessage.Media[0].ID != "thumb" {
			t.Fatalf("%q: cover photo media missing: %+v", tc.languageCode, rich.RichMessage.Media)
		}
		markup, ok := rich.ReplyMarkup.(*telego.InlineKeyboardMarkup)
		if !ok || markup == nil {
			t.Fatalf("%q: start buttons missing", tc.languageCode)
		}
		var texts []string
		for _, row := range markup.InlineKeyboard {
			for _, button := range row {
				texts = append(texts, button.Text+"|"+button.CallbackData+"|"+button.URL)
			}
		}
		joined := strings.Join(texts, "\n")
		for _, want := range []string{tc.wantButton, "menu_howto", "menu_commands", "menu_language", "startgroup=true"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("%q: buttons missing %q:\n%s", tc.languageCode, want, joined)
			}
		}
	}
}

func TestPrivateStartFallsBackToText(t *testing.T) {
	api := newMockBotAPI()
	api.SendRichMessageErr = errors.New("rich rejected")
	cmd, _ := newLanguageHandlers(api, &fakeLanguageStore{})
	privateStart(cmd, &telego.User{ID: 7, FirstName: "Ana", LanguageCode: "pt-br"})

	if len(api.SentMessages) != 1 {
		t.Fatalf("fallback text not sent: %+v", api.SentMessages)
	}
	if !strings.Contains(api.SentMessages[0].Text, "Bem-vindo ao UnoKamikaze") {
		t.Fatalf("unexpected fallback: %s", api.SentMessages[0].Text)
	}
	if api.SentMessages[0].ReplyMarkup == nil {
		t.Fatal("fallback must keep the start buttons")
	}
}

func TestSavedLanguageWinsOverDetection(t *testing.T) {
	api := newMockBotAPI()
	store := &fakeLanguageStore{saved: map[int64]string{7: "ru"}}
	cmd, _ := newLanguageHandlers(api, store)
	privateStart(cmd, &telego.User{ID: 7, FirstName: "Ana", LanguageCode: "pt-br"})
	if len(api.SentRichMessages) != 1 ||
		!strings.Contains(api.SentRichMessages[0].RichMessage.HTML, "Добро пожаловать") {
		t.Fatalf("saved language ignored: %+v", api.SentRichMessages)
	}
}

func TestLanguagePickerSavesAndResendsStart(t *testing.T) {
	api := newMockBotAPI()
	store := &fakeLanguageStore{}
	_, cb := newLanguageHandlers(api, store)
	user := telego.User{ID: 7, FirstName: "Ana", LanguageCode: "pt-br"}
	message := &telego.Message{MessageID: 3, Chat: telego.Chat{ID: 7, Type: "private"}}

	cb.HandleCallback(context.Background(), &telego.CallbackQuery{
		ID: "1", From: user, Message: message, Data: "menu_language",
	})
	if len(api.SentMessages) != 1 || api.SentMessages[0].ReplyMarkup == nil {
		t.Fatalf("language picker not sent: %+v", api.SentMessages)
	}
	picker := api.SentMessages[0].ReplyMarkup.(*telego.InlineKeyboardMarkup)
	var flags []string
	for _, row := range picker.InlineKeyboard {
		for _, button := range row {
			flags = append(flags, button.Text+"|"+button.CallbackData+"|"+button.Style)
		}
	}
	// Current language (pt, detected) green; the rest blue.
	joined := strings.Join(flags, "\n")
	if !strings.Contains(joined, "lang_pt|"+telego.ButtonStyleSuccess) {
		t.Fatalf("selected language must be green: %v", flags)
	}
	for _, code := range []string{"lang_en", "lang_es", "lang_ru"} {
		if !strings.Contains(joined, code+"|"+telego.ButtonStylePrimary) {
			t.Fatalf("%s must be blue: %v", code, flags)
		}
	}
	for _, want := range []string{"🇬🇧", "🇧🇷", "🇪🇸", "🇷🇺", "lang_en", "lang_pt", "lang_es", "lang_ru"} {
		if !strings.Contains(strings.Join(flags, "\n"), want) {
			t.Fatalf("picker missing %q: %v", want, flags)
		}
	}

	cb.HandleCallback(context.Background(), &telego.CallbackQuery{
		ID: "2", From: user, Message: message, Data: "lang_es",
	})
	if store.saved[7] != "es" {
		t.Fatalf("choice not saved: %+v", store.saved)
	}
	if len(api.SentRichMessages) != 1 ||
		!strings.Contains(api.SentRichMessages[0].RichMessage.HTML, "Bienvenido a UnoKamikaze") {
		t.Fatalf("start not re-sent in Spanish: %+v", api.SentRichMessages)
	}
	if len(api.AnsweredCallbacks) == 0 ||
		!strings.Contains(api.AnsweredCallbacks[len(api.AnsweredCallbacks)-1].Text, "español") {
		t.Fatalf("confirmation toast missing: %+v", api.AnsweredCallbacks)
	}
}

func TestMenuButtonsAnswerInUserLanguage(t *testing.T) {
	api := newMockBotAPI()
	_, cb := newLanguageHandlers(api, &fakeLanguageStore{})
	user := telego.User{ID: 7, FirstName: "Ana", LanguageCode: "ru"}
	message := &telego.Message{MessageID: 3, Chat: telego.Chat{ID: 7, Type: "private"}}

	cb.HandleCallback(context.Background(), &telego.CallbackQuery{
		ID: "1", From: user, Message: message, Data: "menu_howto",
	})
	cb.HandleCallback(context.Background(), &telego.CallbackQuery{
		ID: "2", From: user, Message: message, Data: "menu_commands",
	})
	if len(api.SentMessages) != 2 {
		t.Fatalf("menu panels not sent: %+v", api.SentMessages)
	}
	if !strings.Contains(api.SentMessages[0].Text, "Как играть") ||
		!strings.Contains(api.SentMessages[0].Text, "Правила") {
		t.Fatalf("howto not in Russian: %s", api.SentMessages[0].Text)
	}
	if !strings.Contains(api.SentMessages[1].Text, "Команды") ||
		!strings.Contains(api.SentMessages[1].Text, "/newgame") {
		t.Fatalf("commands not in Russian: %s", api.SentMessages[1].Text)
	}
}

// Language changes only via the button: no /language command exists.
func TestNoLanguageCommand(t *testing.T) {
	if _, ok := resolveCommand("language"); ok {
		t.Fatal("/language must not resolve; language is a button")
	}
	api := newMockBotAPI()
	cmd, _ := newLanguageHandlers(api, &fakeLanguageStore{})
	cmd.HandleMessage(context.Background(), &telego.Message{
		MessageID: 1,
		Chat:      telego.Chat{ID: 7, Type: "private"},
		From:      &telego.User{ID: 7, FirstName: "Ana", LanguageCode: "pt-br"},
		Text:      "/language",
	})
	if len(api.SentMessages) != 0 || len(api.SentRichMessages) != 0 {
		t.Fatal("/language produced a reply")
	}
}

func TestHelpFollowsUserLanguage(t *testing.T) {
	for code, want := range map[string]string{
		"pt-br": "Comandos", "en": "Commands", "es": "Comandos", "ru": "Команды",
	} {
		help := RenderHelpLang(i18n.Detect(code), "unokamikaze")
		if !strings.Contains(help, want) || !strings.Contains(help, "/newgame") {
			t.Fatalf("%s help missing %q", code, want)
		}
	}
}
