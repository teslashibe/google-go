package google

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	docsapi "google.golang.org/api/docs/v1"
)

// DocumentThreads contains the native Docs discussion threads and their replies.
type DocumentThreads struct {
	DocumentID  string                      `json:"document_id"`
	RevisionID  string                      `json:"revision_id,omitempty"`
	Comments    []*docsapi.CommentThread    `json:"comments"`
	Suggestions []*docsapi.SuggestionThread `json:"suggestions"`
}

// ListDocumentThreads reads plain text and thread metadata without the document body.
func (m *Manager) ListDocumentThreads(ctx context.Context, account, documentID string) (DocumentThreads, error) {
	if strings.TrimSpace(documentID) == "" {
		return DocumentThreads{}, ErrInvalidInput
	}
	c, err := m.Resolve(account)
	if err != nil {
		return DocumentThreads{}, err
	}
	const post = "postId,content,author(displayName,me),createTime,updateTime,commentAction,suggestionAction,deleted"
	const discussion = "headPost(" + post + "),replies(" + post + ")"
	doc, err := c.docs.Documents.Get(documentID).IncludeTabsContent(true).
		CommentsViewMode("COMMENTS_VIEW_MODE_INCLUDED").SuggestionsViewMode("SUGGESTIONS_INLINE").
		Fields("documentId,revisionId,comments(commentId,status,plainTextQuote," + discussion +
			"),suggestions(suggestionId,status,summaryText," + discussion + ")").Context(ctx).Do()
	if err != nil {
		return DocumentThreads{}, err
	}
	return DocumentThreads{
		DocumentID: doc.DocumentId, RevisionID: doc.RevisionId,
		Comments: doc.Comments, Suggestions: doc.Suggestions,
	}, nil
}

// DocumentSuggestionResult identifies the new suggestion threads for a replacement.
type DocumentSuggestionResult struct {
	DocumentEditResult
	SuggestionIDs []string `json:"suggestion_ids,omitempty"`
}

// SuggestDocumentText proposes every matching replacement for review in Docs.
func (m *Manager) SuggestDocumentText(ctx context.Context, account, documentID string, req DocumentReplaceTextRequest) (DocumentSuggestionResult, error) {
	res, err := m.replaceDocumentText(ctx, account, documentID, req, "SUGGEST")
	if err != nil {
		return DocumentSuggestionResult{}, err
	}
	out := DocumentSuggestionResult{DocumentEditResult: documentEditResult(res)}
	for _, suggestion := range res.SuggestionResponses {
		if suggestion != nil {
			out.SuggestionIDs = append(out.SuggestionIDs, suggestion.CreatedSuggestionIds...)
		}
	}
	if res.CommentUpdateState == "NO_UPDATES_REQUESTED" && out.OccurrencesChanged == 0 && len(out.SuggestionIDs) == 0 {
		return out, nil
	}
	return out, checkThreadSave(res)
}

// Docs can commit document changes even when thread creation fails. A blind
// retry could duplicate a write, including after a successful HTTP response.
func checkThreadSave(res *docsapi.BatchUpdateDocumentResponse) error {
	if res.CommentUpdateState != "ALL_SAVED" {
		return fmt.Errorf("google: Docs did not confirm saving the thread (commentUpdateState=%q); check the document before retrying", res.CommentUpdateState)
	}
	return nil
}

// DocumentCommentRequest anchors a comment to an exact quote in one paragraph.
type DocumentCommentRequest struct {
	Quote   string `json:"quote"`
	Content string `json:"content"`
	TabID   string `json:"tab_id,omitempty"`
}

// CreateDocumentComment finds one literal match across body paragraphs and
// table cells, then pins the comment to the revision used for the lookup.
func (m *Manager) CreateDocumentComment(ctx context.Context, account, documentID string, req DocumentCommentRequest) (*docsapi.CommentThread, error) {
	if strings.TrimSpace(documentID) == "" || strings.TrimSpace(req.Quote) == "" ||
		strings.TrimSpace(req.Content) == "" || len(req.Content) > 2048 || !utf8.ValidString(req.Content) {
		return nil, ErrInvalidInput
	}
	c, err := m.Resolve(account)
	if err != nil {
		return nil, err
	}
	doc, err := c.docs.Documents.Get(documentID).IncludeTabsContent(true).
		SuggestionsViewMode("SUGGESTIONS_INLINE").Fields("revisionId,tabs").Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	if doc.RevisionId == "" {
		return nil, fmt.Errorf("google: Docs did not provide a revision ID for safe anchoring; check editor access")
	}
	anchor, err := findDocumentQuote(doc.Tabs, req.TabID, req.Quote)
	if err != nil {
		return nil, err
	}
	update := &docsapi.BatchUpdateDocumentRequest{
		WriteControl: &docsapi.WriteControl{RequiredRevisionId: doc.RevisionId},
		Requests: []*docsapi.Request{{InsertComment: &docsapi.InsertCommentRequest{
			Range: anchor, Content: req.Content,
		}}},
	}
	res, err := c.docs.Documents.BatchUpdate(documentID, update).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	if err := checkThreadSave(res); err != nil {
		return nil, err
	}
	if len(res.Replies) == 0 || res.Replies[0] == nil || res.Replies[0].InsertComment == nil || res.Replies[0].InsertComment.CommentThread == nil {
		return nil, fmt.Errorf("google: Docs saved the comment without returning a thread; list threads before retrying")
	}
	return res.Replies[0].InsertComment.CommentThread, nil
}

func findDocumentQuote(tabs []*docsapi.Tab, tabID, quote string) (*docsapi.Range, error) {
	var found *docsapi.Range
	var visit func([]*docsapi.Tab) error
	visit = func(tabs []*docsapi.Tab) error {
		for _, tab := range tabs {
			if tab.TabProperties != nil && tab.DocumentTab != nil && tab.DocumentTab.Body != nil {
				id := tab.TabProperties.TabId
				if tabID == "" || tabID == id {
					err := visitDocumentText(tab.DocumentTab.Body.Content, func(start int64, text string) error {
						i := strings.Index(text, quote)
						if i < 0 {
							return nil
						}
						if found != nil || strings.Contains(text[i+1:], quote) {
							return fmt.Errorf("%w: quote matches more than once; specify a tab or a longer quote", ErrInvalidInput)
						}
						start += utf16Length(text[:i])
						found = &docsapi.Range{TabId: id, StartIndex: start, EndIndex: start + utf16Length(quote)}
						return nil
					})
					if err != nil {
						return err
					}
				}
			}
			if err := visit(tab.ChildTabs); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(tabs); err != nil {
		return nil, err
	}
	if found == nil {
		return nil, fmt.Errorf("%w: quote not found in a body paragraph or table cell", ErrInvalidInput)
	}
	return found, nil
}

// Text may span formatting runs. Split at inline objects so a match never
// crosses non-text content or depends on a guessed Docs index.
func visitDocumentText(elements []*docsapi.StructuralElement, visit func(int64, string) error) error {
	for _, el := range elements {
		switch {
		case el.Paragraph != nil:
			var text strings.Builder
			var start, end int64
			for _, part := range el.Paragraph.Elements {
				if text.Len() > 0 && (part.TextRun == nil || part.StartIndex != end) {
					if err := visit(start, text.String()); err != nil {
						return err
					}
					text.Reset()
				}
				if part.TextRun != nil {
					if text.Len() == 0 {
						start = part.StartIndex
					}
					text.WriteString(part.TextRun.Content)
					end = part.EndIndex
				}
			}
			if text.Len() > 0 {
				if err := visit(start, text.String()); err != nil {
					return err
				}
			}
		case el.Table != nil:
			for _, row := range el.Table.TableRows {
				for _, cell := range row.TableCells {
					if err := visitDocumentText(cell.Content, visit); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func utf16Length(s string) int64 {
	var n int64
	for _, r := range s {
		n += int64(utf16.RuneLen(r))
	}
	return n
}
