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
	startThumbCache.clear()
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

func TestLanguagePickerSavesAndEditsStart(t *testing.T) {
	api := newMockBotAPI()
	store := &fakeLanguageStore{}
	_, cb := newLanguageHandlers(api, store)
	user := telego.User{ID: 7, FirstName: "Ana", LanguageCode: "pt-br"}
	message := &telego.Message{MessageID: 3, Chat: telego.Chat{ID: 7, Type: "private"}}

	cb.HandleCallback(context.Background(), &telego.CallbackQuery{
		ID: "1", From: user, Message: message, Data: "menu_language",
	})
	if len(api.SentMessages) != 0 || len(api.EditedMessages) != 1 ||
		api.EditedMessages[0].MessageID != 3 || api.EditedMessages[0].RichMessage == nil ||
		api.EditedMessages[0].ReplyMarkup == nil {
		t.Fatalf("language picker must edit the parent message rich: sent=%+v edited=%+v", api.SentMessages, api.EditedMessages)
	}
	picker := api.EditedMessages[0].ReplyMarkup
	var flags []string
	for _, row := range picker.InlineKeyboard {
		for _, button := range row {
			flags = append(flags, button.Text+"|"+button.CallbackData+"|"+button.Style)
		}
	}
	// No Automatic button: only the four languages, current (detected
	// pt) green, the others blue, back red (danger).
	joined := strings.Join(flags, "\n")
	if strings.Contains(joined, "lang_auto") || strings.Contains(joined, "Automático") {
		t.Fatalf("automatic button must not exist: %v", flags)
	}
	if !strings.Contains(joined, "lang_pt|"+telego.ButtonStyleSuccess) {
		t.Fatalf("current language must be green: %v", flags)
	}
	for _, code := range []string{"lang_en", "lang_es", "lang_ru"} {
		if !strings.Contains(joined, code+"|"+telego.ButtonStylePrimary) {
			t.Fatalf("%s must be blue: %v", code, flags)
		}
	}
	if !strings.Contains(joined, "menu_back|"+telego.ButtonStyleDanger) {
		t.Fatalf("back must be danger: %v", flags)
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
	if len(api.SentRichMessages) != 0 || len(api.EditedMessages) != 2 {
		t.Fatalf("language change must edit, not send: sent=%+v edited=%+v", api.SentRichMessages, api.EditedMessages)
	}
	back := api.EditedMessages[1]
	if back.MessageID != 3 || back.RichMessage == nil ||
		!strings.Contains(back.RichMessage.HTML, "Bienvenido a UnoKamikaze") {
		t.Fatalf("parent not edited back to Spanish /start: %+v", back)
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
	if len(api.SentMessages) != 0 || len(api.EditedMessages) != 2 {
		t.Fatalf("menu panels must edit the parent: sent=%+v edited=%+v", api.SentMessages, api.EditedMessages)
	}
	howto := api.EditedMessages[0]
	if howto.MessageID != 3 || howto.RichMessage == nil ||
		!strings.Contains(howto.RichMessage.HTML, "Как играть") ||
		!strings.Contains(howto.RichMessage.HTML, "<details>") ||
		!strings.Contains(howto.RichMessage.HTML, "Особые карты") {
		t.Fatalf("howto not rich Russian with collapsible sections: %+v", howto)
	}
	commands := api.EditedMessages[1]
	if commands.MessageID != 3 || commands.RichMessage == nil ||
		!strings.Contains(commands.RichMessage.HTML, "Команды") ||
		!strings.Contains(commands.RichMessage.HTML, "/newgame") ||
		!strings.Contains(commands.RichMessage.HTML, "В группе") {
		t.Fatalf("commands not rich Russian: %+v", commands)
	}
	for _, edit := range api.EditedMessages {
		if edit.ReplyMarkup == nil || len(edit.ReplyMarkup.InlineKeyboard) != 1 ||
			edit.ReplyMarkup.InlineKeyboard[0][0].CallbackData != "menu_back" ||
			edit.ReplyMarkup.InlineKeyboard[0][0].Style != telego.ButtonStyleDanger {
			t.Fatalf("panel missing danger back button: %+v", edit.ReplyMarkup)
		}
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

// The cover photo is uploaded once; later /start sends reference the
// cached file_id instead of re-uploading the image bytes every time
// (the 8–10s /start Gabriel measured).
func TestStartThumbFileIDCachedAfterFirstUpload(t *testing.T) {
	api := newMockBotAPI()
	api.RichPhotoFileID = "thumb_file_1"
	cmd, _ := newLanguageHandlers(api, &fakeLanguageStore{})
	user := &telego.User{ID: 7, FirstName: "Ana", LanguageCode: "pt-br"}
	privateStart(cmd, user)
	privateStart(cmd, user)
	if len(api.SentRichMessages) != 2 {
		t.Fatalf("rich sends = %d, want 2", len(api.SentRichMessages))
	}
	first := api.SentRichMessages[0].RichMessage.Media[0].Media.(*telego.InputMediaPhoto)
	if first.Media.File == nil || first.Media.FileID != "" {
		t.Fatalf("first send must upload bytes: %+v", first.Media)
	}
	second := api.SentRichMessages[1].RichMessage.Media[0].Media.(*telego.InputMediaPhoto)
	if second.Media.FileID != "thumb_file_1" || second.Media.File != nil {
		t.Fatalf("second send must reuse file_id, got %+v", second.Media)
	}
	// No blank-line padding in the rich body (the huge gap in the print).
	if strings.Contains(api.SentRichMessages[0].RichMessage.HTML, "<br/><br/>") {
		t.Fatalf("welcome rich body has blank-line padding: %s", api.SentRichMessages[0].RichMessage.HTML)
	}
}

// A stale cached file_id is forgotten and the upload retried once, so
// /start never breaks because Telegram forgot the file.
func TestStartThumbStaleFileIDRetriesUpload(t *testing.T) {
	api := newMockBotAPI()
	api.RichPhotoFileID = "thumb_file_2"
	cmd, _ := newLanguageHandlers(api, &fakeLanguageStore{})
	startThumbCache.set("stale_id")
	api.SendRichMessageErrs = []error{errors.New("wrong file identifier")}
	privateStart(cmd, &telego.User{ID: 7, FirstName: "Ana", LanguageCode: "pt-br"})
	if len(api.SentRichMessages) != 2 || len(api.SentMessages) != 0 {
		t.Fatalf("want cached attempt + upload retry, rich=%d text=%d",
			len(api.SentRichMessages), len(api.SentMessages))
	}
	retry := api.SentRichMessages[1].RichMessage.Media[0].Media.(*telego.InputMediaPhoto)
	if retry.Media.File == nil {
		t.Fatalf("retry must upload bytes: %+v", retry.Media)
	}
	if startThumbCache.get() != "thumb_file_2" {
		t.Fatalf("cache not refreshed: %q", startThumbCache.get())
	}
}

// Back edits the same parent message back to /start; a refused rich
// edit falls back to a text edit of the same message, never a new one.
func TestMenuBackEditsParentAndRichFailureFallsBackToTextEdit(t *testing.T) {
	api := newMockBotAPI()
	_, cb := newLanguageHandlers(api, &fakeLanguageStore{})
	user := telego.User{ID: 7, FirstName: "Ana", LanguageCode: "pt-br"}
	message := &telego.Message{MessageID: 3, Chat: telego.Chat{ID: 7, Type: "private"}}

	cb.HandleCallback(context.Background(), &telego.CallbackQuery{
		ID: "1", From: user, Message: message, Data: "menu_howto",
	})
	cb.HandleCallback(context.Background(), &telego.CallbackQuery{
		ID: "2", From: user, Message: message, Data: "menu_back",
	})
	if len(api.SentMessages) != 0 || len(api.SentRichMessages) != 0 || len(api.EditedMessages) != 2 {
		t.Fatalf("panels must only edit: sent=%d rich=%d edited=%d",
			len(api.SentMessages), len(api.SentRichMessages), len(api.EditedMessages))
	}
	back := api.EditedMessages[1]
	if back.MessageID != 3 || back.RichMessage == nil ||
		!strings.Contains(back.RichMessage.HTML, "Bem-vindo ao UnoKamikaze") ||
		len(back.RichMessage.Media) != 1 {
		t.Fatalf("back did not restore /start panel: %+v", back)
	}

	api.EditRichMessageErr = errors.New("rich edit refused")
	cb.HandleCallback(context.Background(), &telego.CallbackQuery{
		ID: "3", From: user, Message: message, Data: "menu_commands",
	})
	if len(api.SentMessages) != 0 {
		t.Fatalf("fallback duplicated the message: %+v", api.SentMessages)
	}
	last := api.EditedMessages[len(api.EditedMessages)-1]
	if last.MessageID != 3 || last.RichMessage != nil || !strings.Contains(last.Text, "Comandos") {
		t.Fatalf("fallback must text-edit the same message: %+v", last)
	}
}

// Without a manual pick, texts follow the Telegram language_code on
// every message and detection is never persisted.
func TestDetectionFollowsTelegramAndIsNotPersisted(t *testing.T) {
	api := newMockBotAPI()
	store := &fakeLanguageStore{}
	cmd, _ := newLanguageHandlers(api, store)
	privateStart(cmd, &telego.User{ID: 7, FirstName: "Ana", LanguageCode: "pt-br"})
	privateStart(cmd, &telego.User{ID: 7, FirstName: "Ana", LanguageCode: "en"})
	if len(store.saved) != 0 {
		t.Fatalf("detection must not be persisted: %+v", store.saved)
	}
	if !strings.Contains(api.SentRichMessages[0].RichMessage.HTML, "Bem-vindo") ||
		!strings.Contains(api.SentRichMessages[1].RichMessage.HTML, "Welcome") {
		t.Fatalf("texts did not follow Telegram language: %q / %q",
			api.SentRichMessages[0].RichMessage.HTML, api.SentRichMessages[1].RichMessage.HTML)
	}
}

// There is no Automatic button: a stale lang_auto callback from an old
// message must not clear a manual pick, and without a manual pick the
// hidden automatic default follows the Telegram language.
func TestNoAutomaticButtonAndHiddenDefaultFollowsTelegram(t *testing.T) {
	api := newMockBotAPI()
	store := &fakeLanguageStore{saved: map[int64]string{7: "pt"}}
	cmd, cb := newLanguageHandlers(api, store)
	user := telego.User{ID: 7, FirstName: "Ana", LanguageCode: "en"}
	message := &telego.Message{MessageID: 3, Chat: telego.Chat{ID: 7, Type: "private"}}

	cb.HandleCallback(context.Background(), &telego.CallbackQuery{
		ID: "1", From: user, Message: message, Data: "lang_auto",
	})
	if store.saved[7] != "pt" {
		t.Fatalf("stale lang_auto must not clear the manual pick: %+v", store.saved)
	}
	if len(api.EditedMessages) != 0 {
		t.Fatalf("stale lang_auto must not edit: %+v", api.EditedMessages)
	}
	// User 8 never picked: hidden automatic follows the app language.
	privateStart(cmd, &telego.User{ID: 8, FirstName: "Bia", LanguageCode: "en"})
	privateStart(cmd, &telego.User{ID: 8, FirstName: "Bia", LanguageCode: "ru"})
	if len(store.saved) != 1 {
		t.Fatalf("detection must not be persisted: %+v", store.saved)
	}
	last := api.SentRichMessages[len(api.SentRichMessages)-1]
	if !strings.Contains(last.RichMessage.HTML, "Добро пожаловать") {
		t.Fatalf("hidden automatic did not follow Telegram: %s", last.RichMessage.HTML)
	}
}

// /help is rich with collapsible sections in the user language, and a
// refused rich send falls back to one plain-text help, never duplicated.
func TestHelpRichCollapsibleAndFallback(t *testing.T) {
	api := newMockBotAPI()
	cmd, _ := newLanguageHandlers(api, &fakeLanguageStore{})
	cmd.HandleMessage(context.Background(), &telego.Message{
		MessageID: 1,
		Chat:      telego.Chat{ID: 7, Type: "private"},
		From:      &telego.User{ID: 7, FirstName: "Ana", LanguageCode: "en"},
		Text:      "/help",
	})
	if len(api.SentRichMessages) != 1 || len(api.SentMessages) != 0 {
		t.Fatalf("help must be one rich message: rich=%d text=%d", len(api.SentRichMessages), len(api.SentMessages))
	}
	html := api.SentRichMessages[0].RichMessage.HTML
	for _, want := range []string{"Help", "<details>", "Commands", "How to play", "Special cards", "House rules", "/newgame"} {
		if !strings.Contains(html, want) {
			t.Fatalf("rich help missing %q: %s", want, html)
		}
	}
	if strings.Count(html, "<details>") < 5 {
		t.Fatalf("rich help sections must collapse: %s", html)
	}

	api.SendRichMessageErr = errors.New("rich refused")
	cmd.HandleMessage(context.Background(), &telego.Message{
		MessageID: 2,
		Chat:      telego.Chat{ID: 7, Type: "private"},
		From:      &telego.User{ID: 7, FirstName: "Ana", LanguageCode: "en"},
		Text:      "/help",
	})
	if len(api.SentMessages) != 1 || !strings.Contains(api.SentMessages[0].Text, "Commands") {
		t.Fatalf("fallback must be one text help: %+v", api.SentMessages)
	}
}
