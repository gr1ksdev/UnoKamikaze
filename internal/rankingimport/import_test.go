package rankingimport

import (
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
)

const samplePythonRanking = `Ranking del mes 
❀ೃ ⩜⃝ Melinda ⩜⃝ೃ❀ೃ - 3
༒☠︎ 𝑮𝒐𝒍 𝑫. 𝑹𝒐𝒈𝒆𝒓 ☠︎༒ - 13
Volin - 10
🐺࿎° Lipe °×࿎🐾 - 5
.ᵛ‌ᵎᵖ❥‌‌📀𝄟⃝ĐĴ ¥ŇĐ¥🇴ғ‌ғɪᴄ‌ɪᴀł 𝄟⃝📀➺⍣⃟ ༻ - 1
hummingbird - 17
rafa - 1
ﾟ‌꯭‌💜𝄞🅼u‌lђe‌r‌🅼a‌r‌a‌v‌i‌lђa‌‌꯭‌💜𝄞 - 3
🐈 𝕷𝖎𝖆𝖓𝖆 𝕻𝖆𝖓𝖙𝖊𝖗 - 1
𓆩‌꯫𝄄 ‌ 🥃‌꯭.𝝡꯭𝝰᪳𝗿‌𝗿‌𝝴꯭᪳𝝶‌𝘁꯭❍‌.Sᴘ᪵🎭🍻🤟❍꯭꯭𝄄𝄀𝄄𓆪 - 1
𝔽𝕃𝕆𝕎𝔼ℝ - 5
🖤 Cowboy team 🖤 - 2
Sofia - 2
♡ 𝓝𝓪𝓽𝓽𝔂 ♑ ♡ ☠︎ - 1
⋆⃟❥⃝ ⋆⃟💖 ℝ𝕠𝕤𝕚𝕝𝕖𝕟𝕖 - 1
𝓒𝔈𝔏𝔏𝔒 - 2`

func TestParseSamplePythonRanking(t *testing.T) {
	now := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
	imp, err := Parse(-100123, 99, samplePythonRanking, now)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(imp.Entries) != 16 {
		t.Fatalf("expected 16 entries, got %d", len(imp.Entries))
	}
	if imp.Entries[0].ImportedName != "❀ೃ ⩜⃝ Melinda ⩜⃝ೃ❀ೃ" || imp.Entries[0].Score != 300 || imp.Entries[0].Wins() != 3 {
		t.Fatalf("unexpected first entry: %+v", imp.Entries[0])
	}
	if imp.Entries[5].ImportedName != "hummingbird" || imp.Entries[5].Score != 1700 || imp.Entries[5].Wins() != 17 {
		t.Fatalf("unexpected sixth entry: %+v", imp.Entries[5])
	}
	if imp.Entries[15].ImportedName != "𝓒𝔈𝔏𝔏𝔒" || imp.Entries[15].Score != 200 {
		t.Fatalf("unexpected last entry: %+v", imp.Entries[15])
	}
	for _, e := range imp.Entries {
		if e.Status != Unresolved {
			t.Fatalf("expected unresolved status for line %d (%s), got %s (%s)", e.Line, e.ImportedName, e.Status, e.Error)
		}
	}
}

func TestParsePreservesInternalHyphensAndRejectsEmptyOrHeaderOnly(t *testing.T) {
	now := time.Now().UTC()
	if _, err := Parse(-100, 1, "Ranking del mes \n  \n", now); err != ErrInvalid {
		t.Fatalf("expected ErrInvalid for header-only input, got %v", err)
	}
	imp, err := Parse(-100, 1, "João - Pedro - 4\nbad line\n", now)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(imp.Entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(imp.Entries))
	}
	if imp.Entries[0].ImportedName != "João - Pedro" || imp.Entries[0].Score != 400 || imp.Entries[0].Status != Unresolved {
		t.Fatalf("unexpected first entry: %+v", imp.Entries[0])
	}
	if imp.Entries[1].Status != Invalid {
		t.Fatalf("expected second entry Invalid, got %+v", imp.Entries[1])
	}
}

func TestReconcileMatchesAndProtectsAppliedAndAmbiguous(t *testing.T) {
	now := time.Now().UTC()
	appliedAt := now.Add(-time.Minute)
	volinID := int64(10)

	entries := []Entry{
		{ID: "1", Line: 1, ImportedName: "Volin", Score: ranking.Units(1000), LinkedUserID: &volinID, Status: Linked, AppliedAt: &appliedAt},
		{ID: "2", Line: 2, ImportedName: "@volin_user", Score: ranking.Units(200), Status: Unresolved},
		{ID: "3", Line: 3, ImportedName: "Sofia", Score: ranking.Units(200), Status: Unresolved},
		{ID: "4", Line: 4, ImportedName: "rafa", Score: ranking.Units(100), Status: Unresolved},
		{ID: "5", Line: 5, ImportedName: "Unknown", Score: ranking.Units(500), Status: Unresolved},
	}
	users := []groups.KnownUser{
		{ChatID: -100, UserID: 10, DisplayName: "Volin", Username: "volin_user"},
		{ChatID: -100, UserID: 20, DisplayName: "Sofia"},
		{ChatID: -100, UserID: 21, DisplayName: "Sofia"},
		{ChatID: -100, UserID: 30, DisplayName: "rafa"},
	}

	got := Reconcile(entries, users)

	if got[0].Status != Linked || *got[0].LinkedUserID != 10 || got[0].AppliedAt == nil {
		t.Fatalf("applied entry was altered: %+v", got[0])
	}
	// Entry 2 matches user 10, which is already claimed by applied entry 1 -> Ambiguous.
	if got[1].Status != Ambiguous || got[1].LinkedUserID != nil {
		t.Fatalf("expected entry 2 to be Ambiguous due to prior claim on user 10, got %+v", got[1])
	}
	// Entry 3 matches two users named Sofia -> Ambiguous.
	if got[2].Status != Ambiguous || got[2].LinkedUserID != nil {
		t.Fatalf("expected entry 3 to be Ambiguous, got %+v", got[2])
	}
	// Entry 4 uniquely matches user 30 -> Linked.
	if got[3].Status != Linked || got[3].LinkedUserID == nil || *got[3].LinkedUserID != 30 {
		t.Fatalf("expected entry 4 Linked to 30, got %+v", got[3])
	}
	// Entry 5 has no match -> Unresolved.
	if got[4].Status != Unresolved || got[4].LinkedUserID != nil {
		t.Fatalf("expected entry 5 Unresolved, got %+v", got[4])
	}
}
