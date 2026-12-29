package telegram

import (
	"context"
	"sync"

	"github.com/mymmrac/telego"
)

type mockBotAPI struct {
	mu sync.Mutex

	GetMeCalls         int
	MeUser             *telego.BotFullInfo
	MeErr              error
	WebhookInfo        *telego.WebhookInfo
	WebhookErr         error
	SetWebhookErr      error
	SetWebhookErrs     []error
	DeleteWebhookErr   error
	SetWebhookCalls    []telego.SetWebhookParams
	DeleteWebhookCalls []telego.DeleteWebhookParams
	GetUpdatesCalls    []telego.GetUpdatesParams
	CommandsErr        error
	ChatMemberErr      error
	ChatMembers        map[int64]telego.ChatMember

	SentMessages            []telego.SendMessageParams
	SentRichMessages        []telego.SendRichMessageParams
	SendRichMessageErr      error
	SendRichMessageErrs     []error
	RichPhotoFileID         string
	EditMessageErr          error
	EditRichMessageErr      error
	SentRichDrafts          []telego.SendRichMessageDraftParams
	SendRichDraftErr        error
	RichCallOrder           []string
	SentStickers            []telego.SendStickerParams
	SentPhotos              []telego.SendPhotoParams
	SendPhotoErr            error
	SendPhotoFileIDErr      error
	PhotoFileID             string
	SentPhotoSignal         chan struct{}
	SendPhotoCtx            context.Context
	SendPhotoCtxErr         error
	SentReactions           []telego.SetMessageReactionParams
	DeletedMessages         []telego.DeleteMessageParams
	EditedMessages          []telego.EditMessageTextParams
	EditedMarkups           []telego.EditMessageReplyMarkupParams
	AnsweredInlines         []telego.AnswerInlineQueryParams
	inlineQueryErr          error
	inlineQueryAlwaysErr    bool
	AnsweredCallbacks       []telego.AnswerCallbackQueryParams
	RegisteredCommands      []telego.BotCommand
	MyCommands              []telego.BotCommand
	MyCommandsByLanguage    map[string][]telego.BotCommand
	CommandRegistrations    []telego.SetMyCommandsParams
	DeletedCommandScopes    []telego.BotCommandScope
	DeletedCommandLanguages []string
	SentMessageSignal       chan struct{}

	UpdatesChan chan telego.Update
}

func newMockBotAPI() *mockBotAPI {
	return &mockBotAPI{
		MeUser: &telego.BotFullInfo{
			ID:                    12345,
			FirstName:             "UnoKamikaze",
			Username:              "unokamikaze",
			SupportsInlineQueries: true,
		},
		WebhookInfo: &telego.WebhookInfo{
			URL: "",
		},
		UpdatesChan:       make(chan telego.Update, 100),
		ChatMembers:       make(map[int64]telego.ChatMember),
		SentMessageSignal: make(chan struct{}, 100),
	}
}

func (m *mockBotAPI) GetMe(ctx context.Context) (*telego.BotFullInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.GetMeCalls++
	return m.MeUser, m.MeErr
}

func (m *mockBotAPI) GetWebhookInfo(ctx context.Context) (*telego.WebhookInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.WebhookInfo, m.WebhookErr
}

func (m *mockBotAPI) SetWebhook(ctx context.Context, params *telego.SetWebhookParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.SetWebhookCalls = append(m.SetWebhookCalls, *params)
	}
	if len(m.SetWebhookErrs) > 0 {
		err := m.SetWebhookErrs[0]
		m.SetWebhookErrs = m.SetWebhookErrs[1:]
		return err
	}
	if m.SetWebhookErr != nil {
		return m.SetWebhookErr
	}
	if params != nil {
		if m.WebhookInfo == nil {
			m.WebhookInfo = &telego.WebhookInfo{}
		}
		m.WebhookInfo.URL = params.URL
	}
	return nil
}

func (m *mockBotAPI) DeleteWebhook(ctx context.Context, params *telego.DeleteWebhookParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.DeleteWebhookCalls = append(m.DeleteWebhookCalls, *params)
	}
	if m.WebhookInfo == nil {
		m.WebhookInfo = &telego.WebhookInfo{}
	}
	m.WebhookInfo.URL = ""
	return m.DeleteWebhookErr
}

func (m *mockBotAPI) SetMyCommands(ctx context.Context, params *telego.SetMyCommandsParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.RegisteredCommands = params.Commands
		m.CommandRegistrations = append(m.CommandRegistrations, *params)
	}
	return m.CommandsErr
}

func (m *mockBotAPI) GetMyCommands(ctx context.Context, params *telego.GetMyCommandsParams) ([]telego.BotCommand, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil && params.LanguageCode != "" && m.MyCommandsByLanguage != nil {
		if commands, ok := m.MyCommandsByLanguage[params.LanguageCode]; ok {
			return commands, nil
		}
	}
	return m.MyCommands, nil
}

func (m *mockBotAPI) DeleteMyCommands(ctx context.Context, params *telego.DeleteMyCommandsParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.DeletedCommandScopes = append(m.DeletedCommandScopes, params.Scope)
	if params != nil {
		m.DeletedCommandLanguages = append(m.DeletedCommandLanguages, params.LanguageCode)
	}
	return m.CommandsErr
}

func (m *mockBotAPI) GetChatMember(ctx context.Context, params *telego.GetChatMemberParams) (telego.ChatMember, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ChatMemberErr != nil {
		return nil, m.ChatMemberErr
	}
	if params == nil {
		return nil, nil
	}
	return m.ChatMembers[params.UserID], nil
}

func (m *mockBotAPI) UpdatesViaLongPolling(
	ctx context.Context,
	params *telego.GetUpdatesParams,
	options ...telego.LongPollingOption,
) (<-chan telego.Update, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		copyParams := *params
		copyParams.AllowedUpdates = append([]string(nil), params.AllowedUpdates...)
		m.GetUpdatesCalls = append(m.GetUpdatesCalls, copyParams)
	}
	return m.UpdatesChan, nil
}

func (m *mockBotAPI) SendMessage(ctx context.Context, params *telego.SendMessageParams) (*telego.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.SentMessages = append(m.SentMessages, *params)
	}
	select {
	case m.SentMessageSignal <- struct{}{}:
	default:
	}
	return &telego.Message{MessageID: len(m.SentMessages)}, nil
}

func (m *mockBotAPI) SendRichMessageDraft(ctx context.Context, params *telego.SendRichMessageDraftParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.SentRichDrafts = append(m.SentRichDrafts, *params)
	}
	m.RichCallOrder = append(m.RichCallOrder, "draft")
	return m.SendRichDraftErr
}

func (m *mockBotAPI) SendRichMessage(ctx context.Context, params *telego.SendRichMessageParams) (*telego.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.SentRichMessages = append(m.SentRichMessages, *params)
	}
	m.RichCallOrder = append(m.RichCallOrder, "final")
	if len(m.SendRichMessageErrs) > 0 {
		err := m.SendRichMessageErrs[0]
		m.SendRichMessageErrs = m.SendRichMessageErrs[1:]
		if err != nil {
			return nil, err
		}
	}
	if m.SendRichMessageErr != nil {
		return nil, m.SendRichMessageErr
	}
	msg := &telego.Message{MessageID: len(m.SentRichMessages)}
	if m.RichPhotoFileID != "" {
		msg.RichMessage = &telego.RichMessage{Blocks: []telego.RichBlock{
			&telego.RichBlockPhoto{Type: telego.BlockTypePhoto, Photo: []telego.PhotoSize{
				{FileID: "small_" + m.RichPhotoFileID}, {FileID: m.RichPhotoFileID},
			}},
		}}
	}
	return msg, nil
}

func (m *mockBotAPI) SendSticker(ctx context.Context, params *telego.SendStickerParams) (*telego.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.SentStickers = append(m.SentStickers, *params)
	}
	return &telego.Message{MessageID: len(m.SentStickers)}, nil
}

func (m *mockBotAPI) SendPhoto(ctx context.Context, params *telego.SendPhotoParams) (*telego.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.SendPhotoCtx = ctx
	m.SendPhotoCtxErr = ctx.Err()
	if params != nil {
		m.SentPhotos = append(m.SentPhotos, *params)
	}
	if m.SentPhotoSignal != nil {
		select {
		case m.SentPhotoSignal <- struct{}{}:
		default:
		}
	}
	if m.SendPhotoErr != nil {
		return nil, m.SendPhotoErr
	}
	if m.SendPhotoFileIDErr != nil && params.Photo.FileID != "" {
		return nil, m.SendPhotoFileIDErr
	}
	msg := &telego.Message{MessageID: len(m.SentPhotos)}
	if m.PhotoFileID != "" {
		msg.Photo = []telego.PhotoSize{{FileID: "small_" + m.PhotoFileID}, {FileID: m.PhotoFileID}}
	}
	return msg, nil
}

func (m *mockBotAPI) DeleteMessage(ctx context.Context, params *telego.DeleteMessageParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.DeletedMessages = append(m.DeletedMessages, *params)
	}
	return nil
}

func (m *mockBotAPI) EditMessageText(ctx context.Context, params *telego.EditMessageTextParams) (*telego.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.EditedMessages = append(m.EditedMessages, *params)
		if params.RichMessage != nil && m.EditRichMessageErr != nil {
			return nil, m.EditRichMessageErr
		}
	}
	if m.EditMessageErr != nil {
		return nil, m.EditMessageErr
	}
	msg := &telego.Message{MessageID: 1}
	if params != nil {
		msg.MessageID = params.MessageID
	}
	if m.RichPhotoFileID != "" {
		msg.RichMessage = &telego.RichMessage{Blocks: []telego.RichBlock{
			&telego.RichBlockPhoto{Type: telego.BlockTypePhoto, Photo: []telego.PhotoSize{
				{FileID: "small_" + m.RichPhotoFileID}, {FileID: m.RichPhotoFileID},
			}},
		}}
	}
	return msg, nil
}

func (m *mockBotAPI) EditMessageReplyMarkup(ctx context.Context, params *telego.EditMessageReplyMarkupParams) (*telego.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.EditedMarkups = append(m.EditedMarkups, *params)
	}
	return &telego.Message{MessageID: 1}, nil
}

// AnswerInlineQuery fails the first call when inlineQueryErr is set, so the
// handler's article fallback can be exercised in tests. Subsequent calls
// succeed, unless inlineQueryAlwaysErr is set, in which case every call
// fails (expired query / transport down).
func (m *mockBotAPI) AnswerInlineQuery(ctx context.Context, params *telego.AnswerInlineQueryParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.AnsweredInlines = append(m.AnsweredInlines, *params)
	}
	if m.inlineQueryErr != nil && (m.inlineQueryAlwaysErr || len(m.AnsweredInlines) == 1) {
		return m.inlineQueryErr
	}
	return nil
}

func (m *mockBotAPI) AnswerCallbackQuery(ctx context.Context, params *telego.AnswerCallbackQueryParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.AnsweredCallbacks = append(m.AnsweredCallbacks, *params)
	}
	return nil
}

func (m *mockBotAPI) SetMessageReaction(ctx context.Context, params *telego.SetMessageReactionParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if params != nil {
		m.SentReactions = append(m.SentReactions, *params)
	}
	return nil
}

func (m *mockBotAPI) LastSentMessage() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.SentMessages) == 0 {
		return ""
	}
	return m.SentMessages[len(m.SentMessages)-1].Text
}

func (m *mockBotAPI) GetRegisteredCommands() []telego.BotCommand {
	m.mu.Lock()
	defer m.mu.Unlock()
	res := make([]telego.BotCommand, len(m.RegisteredCommands))
	copy(res, m.RegisteredCommands)
	return res
}

func (m *mockBotAPI) GetCommandRegistrations() []telego.SetMyCommandsParams {
	m.mu.Lock()
	defer m.mu.Unlock()
	res := make([]telego.SetMyCommandsParams, len(m.CommandRegistrations))
	copy(res, m.CommandRegistrations)
	return res
}

func (m *mockBotAPI) GetSentReactions() []telego.SetMessageReactionParams {
	m.mu.Lock()
	defer m.mu.Unlock()
	res := make([]telego.SetMessageReactionParams, len(m.SentReactions))
	copy(res, m.SentReactions)
	return res
}
