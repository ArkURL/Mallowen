package attachments

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

func TestAttachmentMarkdownRoundTrip(t *testing.T) {
	doc := richtext.NewDocument(richtext.NewText(""))
	doc.InsertAttachment(&richtext.Attachment{
		Name: "diagram", URL: "mallowen://attachment/abc123", Width: 200, Height: 100,
	})
	md := doc.Text().Markdown()
	if !strings.Contains(md, "mallowen://attachment/abc123") {
		t.Fatalf("attachment URL missing from %q", md)
	}
	parsed := richtext.ParseMarkdown(md)
	if !strings.Contains(parsed.Markdown(), "mallowen://attachment/abc123") {
		t.Fatal("attachment URL did not survive parse")
	}
}
