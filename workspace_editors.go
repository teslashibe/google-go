package google

import (
	"fmt"
	"net/url"
	"strings"
)

// Each editor has a different batch endpoint and write-control contract.
type editorAPI struct {
	host, root, key string
}

var (
	documentAPI = editorAPI{"https://docs.googleapis.com", "/v1/documents", "document_id"}
	sheetAPI    = editorAPI{"https://sheets.googleapis.com", "/v4/spreadsheets", "spreadsheet_id"}
	slideAPI    = editorAPI{"https://slides.googleapis.com", "/v1/presentations", "presentation_id"}
	formAPI     = editorAPI{"https://forms.googleapis.com", "/v1/forms", "form_id"}
	revisionArg = text("required_revision_id", "Fresh revision ID from the same account")
	commentArg  = text("content", "Plain text up to 2,048 UTF-8 bytes")
)

func (e editorAPI) path(w *workspaceCall) string { return e.root + "/" + w.str(e.key) }
func (e editorAPI) get(q url.Values) func(*workspaceCall) (any, error) {
	return func(w *workspaceCall) (any, error) { return w.request("GET", e.host, e.path(w), q, nil) }
}
func (e editorAPI) batch(w *workspaceCall, suggest bool, requests ...object) (any, error) {
	if len(requests) == 0 {
		return nil, ErrInvalidInput
	}
	body := object{"requests": requests}
	control := object{}
	if revision := w.str("required_revision_id"); revision != "" {
		control["requiredRevisionId"] = revision
	}
	if suggest {
		control["writeMode"] = "SUGGEST"
	}
	if len(control) > 0 {
		body["writeControl"] = control
	}
	thread := suggest
	for _, req := range requests {
		if len(req) != 1 {
			return nil, ErrInvalidInput
		}
		for key, value := range req {
			if _, ok := value.(object); !ok {
				return nil, ErrInvalidInput
			}
			switch strings.ToLower(strings.ReplaceAll(key, "_", "")) {
			case "insertcomment", "addcommentreply", "updatecommentpost", "deletecomment", "deletecommentreply",
				"acceptsuggestion", "rejectsuggestion", "deletesuggestion":
				thread = true
			}
		}
	}
	res, err := w.request("POST", e.host, e.path(w)+":batchUpdate", nil, body)
	if err != nil {
		return nil, err
	}
	state := res["commentUpdateState"]
	if (thread && state != "ALL_SAVED") || (state != nil && state != "ALL_SAVED" && state != "NO_UPDATES_REQUESTED") {
		return nil, fmt.Errorf("google: thread save unconfirmed; check the file and its discussions before retrying")
	}
	return res, nil
}

func (e editorAPI) rawBatch(w *workspaceCall) (any, error) {
	var requests []object
	for _, v := range w.list("requests") {
		requests = append(requests, v.(object))
	}
	return e.batch(w, false, requests...)
}

func (e editorAPI) discussionOps(service string) []operation {
	key, comment := id(e.key), id("comment_id")
	args := []argument{key, comment, commentArg}
	if e == documentAPI {
		args = []argument{key, optional(comment), optional(id("suggestion_id")), commentArg}
	}
	ops := []operation{writeOp(service+"_reply", "Reply to one discussion by ID", args, func(w *workspaceCall) (any, error) {
		c, s := w.str("comment_id"), w.str("suggestion_id")
		if (c == "") == (s == "") || len(w.str("content")) > 2048 {
			return nil, ErrInvalidInput
		}
		reply := object{"post": object{"content": w.str("content")}}
		if c != "" {
			reply["commentId"] = c
		} else {
			reply["suggestionId"] = s
		}
		return e.batch(w, false, object{"addCommentReply": reply})
	})}
	for _, action := range []string{"resolve", "reopen"} {
		desc := "Resolve a comment thread"
		if action == "reopen" {
			desc = "Reopen a comment thread"
		}
		ops = append(ops, writeOp(service+"_"+action+"_comment", desc, []argument{key, comment, optional(commentArg)}, func(w *workspaceCall) (any, error) {
			if len(w.str("content")) > 2048 {
				return nil, ErrInvalidInput
			}
			post := w.fields("content")
			post["commentAction"] = strings.ToUpper(action)
			return e.batch(w, false, object{"addCommentReply": object{"commentId": w.str("comment_id"), "post": post}})
		}))
	}
	if e != documentAPI {
		ops = append(ops, readOp(service+"_comments_list", "Read native comment threads and replies without file contents", []argument{key},
			e.get(url.Values{"commentsViewMode": {"COMMENTS_VIEW_MODE_INCLUDED"}, "fields": {"comments"}})))
	}
	return ops
}

func documentOperations() []operation {
	doc := id("document_id")
	tab := optional(id("tab_id"))
	segment := optional(id("segment_id"))
	index := number("index", "UTF-16 position from docs_read", 0, 2147483647)
	start := number("start_index", "Inclusive UTF-16 position", 0, 2147483647)
	end := number("end_index", "Exclusive UTF-16 position", 1, 2147483647)
	at := func(extra ...argument) []argument {
		return append([]argument{doc, revisionArg, tab, segment, index}, extra...)
	}
	span := func(extra ...argument) []argument {
		return append([]argument{doc, revisionArg, tab, segment, start, end}, extra...)
	}
	readTabs := url.Values{"includeTabsContent": {"true"}, "suggestionsViewMode": {"SUGGESTIONS_INLINE"}}
	replace := text("replace", "Replacement text; empty string suggests deletion")
	ops := []operation{
		readOp("docs_read", "Read structured tab contents, styles, inline suggestions and revision ID", []argument{doc}, documentAPI.get(readTabs)),
		readOp("docs_list_tabs", "List document tabs, including their nested tab IDs", []argument{doc}, documentAPI.get(url.Values{
			"includeTabsContent": {"true"}, "fields": {"documentId,revisionId,tabs(tabProperties,childTabs(tabProperties,childTabs(tabProperties)))"},
		})),
		writeOp("docs_create", "Create a blank Google Doc", []argument{text("title", "Document title")}, func(w *workspaceCall) (any, error) {
			return w.request("POST", documentAPI.host, documentAPI.root, nil, w.fields("title"))
		}),
		writeOp("docs_add_tab", "Add a document tab, optionally under a parent tab", []argument{doc, revisionArg, text("title", "Tab title"), optional(id("parent_tab_id"))}, func(w *workspaceCall) (any, error) {
			props := w.fields("title")
			if p := w.str("parent_tab_id"); p != "" {
				props["parentTabId"] = p
			}
			return documentAPI.batch(w, false, object{"addDocumentTab": object{"tabProperties": props}})
		}),
		writeOp("docs_insert_text", "Insert text at a revision-checked UTF-16 index", at(text("text", "Text to insert")), func(w *workspaceCall) (any, error) {
			return documentAPI.batch(w, false, object{"insertText": object{"location": docLocation(w), "text": w.str("text")}})
		}),
		writeOp("docs_insert_table", "Insert a table at a revision-checked index", at(number("rows", "Row count", 1, 1000), number("columns", "Column count", 1, 100)), func(w *workspaceCall) (any, error) {
			b := w.fields("rows", "columns")
			b["location"] = docLocation(w)
			return documentAPI.batch(w, false, object{"insertTable": b})
		}),
		writeOp("docs_insert_image", "Insert an image from an HTTPS URL that Google can fetch", at(text("uri", "Public HTTPS image URL")), func(w *workspaceCall) (any, error) {
			u, err := url.Parse(w.str("uri"))
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
				return nil, ErrInvalidInput
			}
			return documentAPI.batch(w, false, object{"insertInlineImage": object{"location": docLocation(w), "uri": u.String()}})
		}),
		writeOp("docs_delete_range", "Delete a revision-checked text range", span(), docRangeAction("deleteContentRange")),
		writeOp("docs_create_named_range", "Name a revision-checked range in a document tab", span(text("name", "Range name")), docRangeAction("createNamedRange")),
		writeOp("docs_format_text", "Update selected text style fields such as bold, link and fontSize", span(record("style", "Docs TextStyle"), text("fields", "Comma-separated TextStyle field mask")), docRangeAction("updateTextStyle")),
		writeOp("docs_format_paragraph", "Update selected paragraph styles such as alignment and namedStyleType", span(record("style", "Docs ParagraphStyle"), text("fields", "Comma-separated ParagraphStyle field mask")), docRangeAction("updateParagraphStyle")),
		writeOp("docs_suggest_range", "Suggest a replacement for one revision-checked UTF-16 range", span(replace), docRangeAction("suggest")),
		writeOp("docs_suggest_unique", "Suggest a replacement only when a case-sensitive quote occurs exactly once", []argument{doc, tab, text("quote", "Exact text in a single paragraph or table cell"), replace}, suggestUnique),
	}
	for _, part := range []string{"Header", "Footer"} {
		ops = append(ops, writeOp("docs_create_"+strings.ToLower(part), "Create a default document "+strings.ToLower(part), []argument{doc, revisionArg}, func(w *workspaceCall) (any, error) {
			return documentAPI.batch(w, false, object{"create" + part: object{"type": "DEFAULT"}})
		}))
	}
	for _, action := range []string{"accept", "reject"} {
		ops = append(ops, writeOp("docs_"+action+"_suggestion", map[string]string{"accept": "Accept", "reject": "Reject"}[action]+" one Docs suggestion as an editor",
			[]argument{doc, id("suggestion_id"), revisionArg}, func(w *workspaceCall) (any, error) {
				return documentAPI.batch(w, false, object{action + "Suggestion": object{"suggestionId": w.str("suggestion_id")}})
			}))
	}
	return append(ops, documentAPI.discussionOps("docs")...)
}

func docLocation(w *workspaceCall) object {
	loc := w.fields("index")
	if t := w.str("tab_id"); t != "" {
		loc["tabId"] = t
	}
	if s := w.str("segment_id"); s != "" {
		loc["segmentId"] = s
	}
	return loc
}
func docRangeAction(action string) func(*workspaceCall) (any, error) {
	return func(w *workspaceCall) (any, error) {
		if w.input["start_index"].(float64) >= w.input["end_index"].(float64) {
			return nil, ErrInvalidInput
		}
		r := docLocation(w)
		r["startIndex"], r["endIndex"] = w.input["start_index"], w.input["end_index"]
		if action == "suggest" {
			return suggestRange(w, r)
		}
		b := w.fields("name", "fields")
		b["range"] = r
		switch action {
		case "updateTextStyle":
			b["textStyle"] = w.input["style"]
		case "updateParagraphStyle":
			b["paragraphStyle"] = w.input["style"]
		}
		return documentAPI.batch(w, false, object{action: b})
	}
}
func suggestUnique(w *workspaceCall) (any, error) {
	doc, err := w.client.docs.Documents.Get(w.str("document_id")).IncludeTabsContent(true).
		SuggestionsViewMode("SUGGESTIONS_INLINE").Fields("revisionId,tabs").Context(w.ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("google: cannot read document for a suggestion")
	}
	if doc.RevisionId == "" {
		return nil, fmt.Errorf("google: editor access required for revision-checked suggestions")
	}
	r, err := findDocumentQuote(doc.Tabs, w.str("tab_id"), w.str("quote"))
	if err != nil {
		return nil, err
	}
	w.input["required_revision_id"] = doc.RevisionId
	return suggestRange(w, object{"startIndex": r.StartIndex, "endIndex": r.EndIndex, "tabId": r.TabId})
}
func suggestRange(w *workspaceCall, r object) (any, error) {
	requests := []object{{"deleteContentRange": object{"range": r}}}
	if s := w.str("replace"); s != "" {
		loc := object{"index": r["startIndex"]}
		for _, k := range []string{"tabId", "segmentId"} {
			if r[k] != nil {
				loc[k] = r[k]
			}
		}
		requests = append(requests, object{"insertText": object{"location": loc, "text": s}})
	}
	return documentAPI.batch(w, true, requests...)
}

func slideOperations() []operation {
	deck := id("presentation_id")
	ops := []operation{
		readOp("slides_read", "Read slides, layouts, object IDs and revision ID", []argument{deck}, slideAPI.get(nil)),
		readOp("slides_get_page", "Read one slide or page by object ID", []argument{deck, id("page_id")}, func(w *workspaceCall) (any, error) {
			return w.request("GET", slideAPI.host, slideAPI.path(w)+"/pages/"+w.str("page_id"), nil, nil)
		}),
		readOp("slides_export", "Export a presentation to PDF or PowerPoint through Drive", []argument{deck, choice("format", "pdf", "pptx")}, func(w *workspaceCall) (any, error) {
			mt := "application/pdf"
			if w.str("format") == "pptx" {
				mt = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
			}
			return exportDrive(w, w.str("presentation_id"), mt)
		}),
		writeOp("slides_create", "Create a presentation", []argument{text("title", "Presentation name")}, func(w *workspaceCall) (any, error) {
			return w.request("POST", slideAPI.host, slideAPI.root, nil, w.fields("title"))
		}),
		writeOp("slides_batch_update", "Apply native Slides requests to create, edit, reorder or remove slides and objects",
			[]argument{deck, revisionArg, array("requests", "object", "Google Slides v1 Request objects, one operation per object")}, slideAPI.rawBatch),
		writeOp("slides_comment_create", "Anchor a comment to a slide, shape or other page element", []argument{deck, id("object_id"), commentArg, optional(revisionArg)}, func(w *workspaceCall) (any, error) {
			if len(w.str("content")) > 2048 {
				return nil, ErrInvalidInput
			}
			return slideAPI.batch(w, false, object{"insertComment": object{"objectId": w.str("object_id"), "content": w.str("content")}})
		}),
	}
	return append(ops, slideAPI.discussionOps("slides")...)
}

func formOperations() []operation {
	form := id("form_id")
	return []operation{
		readOp("forms_get", "Read a form, its questions and current revision ID", []argument{form}, formAPI.get(nil)),
		writeOp("forms_create", "Create an unpublished Google Form", []argument{text("title", "Form title")}, func(w *workspaceCall) (any, error) {
			return w.request("POST", formAPI.host, formAPI.root, url.Values{"unpublished": {"true"}}, object{"info": w.fields("title")})
		}),
		writeOp("forms_batch_update", "Apply native Forms requests to edit settings, questions, sections and grading",
			[]argument{form, revisionArg, array("requests", "object", "Google Forms v1 Request objects")}, formAPI.rawBatch),
		writeOp("forms_publish", "Set publication and response collection for a Google Form", []argument{form, flag("published", "Make the form accessible"), flag("accepting_responses", "Collect responses")}, func(w *workspaceCall) (any, error) {
			if w.input["published"] == false && w.input["accepting_responses"] == true {
				return nil, ErrInvalidInput
			}
			state := object{"isPublished": w.input["published"], "isAcceptingResponses": w.input["accepting_responses"]}
			return w.request("POST", formAPI.host, formAPI.path(w)+":setPublishSettings", nil, object{"publishSettings": object{"publishState": state}, "updateMask": "publishState"})
		}),
		readOp("forms_responses_list", "List form responses with an optional timestamp filter", paged(form, optional(text("filter", "Forms timestamp comparison"))), func(w *workspaceCall) (any, error) {
			q := w.page("pageSize")
			if v := w.str("filter"); v != "" {
				q.Set("filter", v)
			}
			return w.request("GET", formAPI.host, formAPI.path(w)+"/responses", q, nil)
		}),
		readOp("forms_response_get", "Read one Google Form response", []argument{form, id("response_id")}, func(w *workspaceCall) (any, error) {
			return w.request("GET", formAPI.host, formAPI.path(w)+"/responses/"+w.str("response_id"), nil, nil)
		}),
	}
}
