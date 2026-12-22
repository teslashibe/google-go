package google

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/textproto"
	"net/url"
	"slices"
	"strings"

	gmailapi "google.golang.org/api/gmail/v1"
	"google.golang.org/api/googleapi"
)

const gmailHost = "https://gmail.googleapis.com"
const mailbox = "/gmail/v1/users/me"

func (w *workspaceCall) mail(method, path string, q url.Values, body object) (object, error) {
	return w.request(method, gmailHost, mailbox+path, q, body)
}

func mailOperations() []operation {
	message := id("message_id")
	draft := id("draft_id")
	thread := id("thread_id")
	recipients := array("to", "string", "Recipient addresses")
	cc := optional(array("cc", "string", "Cc addresses"))
	files := array("attachments", "object", "Each item needs filename and data_base64, with optional mime_type; 18 MiB total")
	files.schema["items"] = object{
		"type": "object", "additionalProperties": false, "required": []string{"filename", "data_base64"},
		"properties": object{
			"filename":    object{"type": "string", "description": "File name without path separators"},
			"data_base64": object{"type": "string", "description": "Standard base64 file content"},
			"mime_type":   object{"type": "string", "description": "Media type, default application/octet-stream"},
		},
	}
	compose := []argument{recipients, cc, optional(array("bcc", "string", "Bcc addresses")), text("subject", "Message subject"),
		optional(text("body", "Plain text body")), optional(text("html_body", "HTML body")), optional(thread)}
	return []operation{
		readOp("gmail_get_thread", "Read all messages in a conversation, including bodies and attachment metadata", []argument{thread}, func(w *workspaceCall) (any, error) {
			t, err := w.client.gmail.Users.Threads.Get("me", w.str("thread_id")).Format("full").Context(w.ctx).Do()
			if err != nil {
				return nil, mailReadError(err)
			}
			messages := make([]object, 0, len(t.Messages))
			for _, msg := range t.Messages {
				if msg != nil {
					messages = append(messages, mailView(msg))
				}
			}
			return object{"thread_id": t.Id, "messages": messages}, nil
		}),
		readOp("gmail_attachments_list", "List MIME attachments and embedded files in a Gmail message", []argument{message}, func(w *workspaceCall) (any, error) {
			msg, err := w.message()
			if err != nil {
				return nil, err
			}
			return attachmentInfo(msg.Payload), nil
		}),
		readOp("gmail_attachment_download", "Return attachment bytes as standard base64 by attachment_id or inline part_id",
			[]argument{message, optional(id("attachment_id")), optional(id("part_id"))}, downloadAttachment),
		writeOp("gmail_send_with_attachments", "Send a MIME message with explicit base64 attachments", append(slices.Clone(compose), files), sendOrDraft("send")),
		readOp("gmail_drafts_list", "List saved Gmail drafts, optionally filtered by Gmail search syntax", paged(optional(text("query", "Gmail search query"))), func(w *workspaceCall) (any, error) {
			q := w.page("maxResults")
			if s := w.str("query"); s != "" {
				q.Set("q", s)
			}
			return w.mail("GET", "/drafts", q, nil)
		}),
		readOp("gmail_draft_get", "Review a saved draft, including recipients, body, attachments and current message ID", []argument{draft}, func(w *workspaceCall) (any, error) {
			d, err := w.client.gmail.Users.Drafts.Get("me", w.str("draft_id")).Format("full").Context(w.ctx).Do()
			if err != nil {
				return nil, mailReadError(err)
			}
			if d.Message == nil {
				return nil, fmt.Errorf("google: draft has no message")
			}
			return object{"draft_id": d.Id, "message": mailView(d.Message)}, nil
		}),
		writeOp("gmail_draft_with_attachments", "Create a Gmail draft with explicit base64 attachments", append(slices.Clone(compose), files), sendOrDraft("create")),
		writeOp("gmail_draft_update", "Replace all draft content and recipients, including any attachments", append(slices.Clone(compose), draft, optional(files), id("expected_message_id")), sendOrDraft("update")),
		writeOp("gmail_draft_send", "Send a reviewed draft after checking its current message ID", []argument{draft, id("expected_message_id")}, func(w *workspaceCall) (any, error) {
			if err := checkDraft(w); err != nil {
				return nil, err
			}
			return w.mail("POST", "/drafts/send", nil, object{"id": w.str("draft_id")})
		}),
		writeOp("gmail_draft_delete", "Permanently discard a draft after checking its current message ID", []argument{draft, id("expected_message_id")}, func(w *workspaceCall) (any, error) {
			if err := checkDraft(w); err != nil {
				return nil, err
			}
			return w.mail("DELETE", "/drafts/"+w.str("draft_id"), nil, nil)
		}),
		writeOp("gmail_reply_all", "Preview reply-all recipients, or send only if confirmed_recipients matches the preview",
			[]argument{thread, text("body", "Reply text"), optional(array("confirmed_recipients", "string", "Exact addresses from the preview; omit to preview"))}, replyAll),
		writeOp("gmail_batch_modify", "Add or remove labels on up to 1,000 messages",
			[]argument{array("message_ids", "string", "Gmail message IDs"), optional(array("add", "string", "Label IDs to add")), optional(array("remove", "string", "Label IDs to remove"))}, func(w *workspaceCall) (any, error) {
				if len(w.list("add"))+len(w.list("remove")) == 0 {
					return nil, ErrInvalidInput
				}
				b := object{"ids": w.list("message_ids")}
				if ids := w.list("add"); ids != nil {
					b["addLabelIds"] = ids
				}
				if ids := w.list("remove"); ids != nil {
					b["removeLabelIds"] = ids
				}
				return w.mail("POST", "/messages/batchModify", nil, b)
			}),
		readOp("gmail_filters_list", "List Gmail filters and actions", nil, func(w *workspaceCall) (any, error) { return w.mail("GET", "/settings/filters", nil, nil) }),
		writeOp("gmail_filter_create", "Create a Gmail filter using Gmail FilterCriteria and FilterAction", []argument{record("criteria", "Gmail FilterCriteria"), record("action", "Gmail FilterAction")}, func(w *workspaceCall) (any, error) {
			if len(w.input["criteria"].(object)) == 0 || len(w.input["action"].(object)) == 0 {
				return nil, ErrInvalidInput
			}
			return w.mail("POST", "/settings/filters", nil, w.fields("criteria", "action"))
		}),
		writeOp("gmail_filter_delete", "Delete a Gmail filter by ID", []argument{id("filter_id")}, func(w *workspaceCall) (any, error) {
			return w.mail("DELETE", "/settings/filters/"+w.str("filter_id"), nil, nil)
		}),
		readOp("gmail_aliases_list", "List send-as aliases, signatures and verification status", nil, func(w *workspaceCall) (any, error) {
			return w.mail("GET", "/settings/sendAs", url.Values{"fields": {"sendAs(sendAsEmail,displayName,replyToAddress,signature,isPrimary,isDefault,verificationStatus)"}}, nil)
		}),
		writeOp("gmail_alias_create", "Create a send-as alias using domain-wide delegation; Google may email the address", []argument{id("email"), optional(text("display_name", "Sender name"))}, func(w *workspaceCall) (any, error) {
			b := object{"sendAsEmail": w.str("email")}
			if name := w.str("display_name"); name != "" {
				b["displayName"] = name
			}
			return w.mail("POST", "/settings/sendAs", url.Values{"fields": {"sendAsEmail,displayName,verificationStatus"}}, b)
		}),
		writeOp("gmail_alias_verify", "Email a verification request to a pending alias using domain-wide delegation", []argument{id("email")}, func(w *workspaceCall) (any, error) {
			return w.mail("POST", "/settings/sendAs/"+w.str("email")+"/verify", nil, nil)
		}),
		writeOp("gmail_alias_delete", "Delete a custom send-as alias using domain-wide delegation", []argument{id("email")}, func(w *workspaceCall) (any, error) {
			if strings.EqualFold(w.str("email"), w.client.email) {
				return nil, ErrInvalidInput
			}
			return w.mail("DELETE", "/settings/sendAs/"+w.str("email"), nil, nil)
		}),
		writeOp("gmail_signature_update", "Set or clear the HTML signature on a send-as address", []argument{id("email"), text("signature", "HTML signature or an empty string to clear")}, func(w *workspaceCall) (any, error) {
			return w.mail("PATCH", "/settings/sendAs/"+w.str("email"), url.Values{"fields": {"sendAsEmail,signature"}}, w.fields("signature"))
		}),
		readOp("gmail_vacation_get", "Read the current Gmail vacation responder", nil, func(w *workspaceCall) (any, error) { return w.mail("GET", "/settings/vacation", nil, nil) }),
		writeOp("gmail_vacation_update", "Replace Gmail vacation settings, including dates and recipient restrictions", []argument{record("settings", "Gmail VacationSettings including enableAutoReply")}, func(w *workspaceCall) (any, error) {
			s := w.input["settings"].(object)
			if _, ok := s["enableAutoReply"].(bool); !ok {
				return nil, ErrInvalidInput
			}
			return w.mail("PUT", "/settings/vacation", nil, s)
		}),
	}
}

func mailReadError(err error) error {
	var provider *googleapi.Error
	if errors.As(err, &provider) {
		return fmt.Errorf("google: Gmail HTTP %d; check the ID and account access", provider.Code)
	}
	return fmt.Errorf("google: could not read Gmail data; check the ID and account access")
}

func (w *workspaceCall) message() (*gmailapi.Message, error) {
	msg, err := w.client.gmail.Users.Messages.Get("me", w.str("message_id")).Format("full").Context(w.ctx).Do()
	if err != nil {
		return nil, mailReadError(err)
	}
	return msg, nil
}

func mailView(msg *gmailapi.Message) object {
	headers := mailHeaders(msg)
	return object{"id": msg.Id, "thread_id": msg.ThreadId, "subject": headers["Subject"], "from": headers["From"],
		"to": headers["To"], "cc": headers["Cc"], "bcc": headers["Bcc"], "date": headers["Date"], "body": messageBody(msg),
		"label_ids": msg.LabelIds, "attachments": attachmentInfo(msg.Payload)}
}

func mailHeaders(msg *gmailapi.Message) map[string]string {
	headers := map[string]string{}
	if msg.Payload == nil {
		return headers
	}
	for _, header := range msg.Payload.Headers {
		if header == nil {
			continue
		}
		key := textproto.CanonicalMIMEHeaderKey(header.Name)
		if (key == "To" || key == "Cc" || key == "Bcc") && headers[key] != "" {
			headers[key] += ", " + header.Value
		} else {
			headers[key] = header.Value
		}
	}
	return headers
}

func walkMIME(p *gmailapi.MessagePart, visit func(*gmailapi.MessagePart)) {
	if p == nil {
		return
	}
	if p.Body != nil && (p.Filename != "" || p.Body.AttachmentId != "") {
		visit(p)
	}
	for _, child := range p.Parts {
		walkMIME(child, visit)
	}
}

func attachmentInfo(root *gmailapi.MessagePart) []object {
	items := []object{}
	walkMIME(root, func(p *gmailapi.MessagePart) {
		items = append(items, object{"filename": p.Filename, "mime_type": p.MimeType, "attachment_id": p.Body.AttachmentId, "part_id": p.PartId, "size": p.Body.Size})
	})
	return items
}

func downloadAttachment(w *workspaceCall) (any, error) {
	aid, part := w.str("attachment_id"), w.str("part_id")
	if (aid == "") == (part == "") {
		return nil, ErrInvalidInput
	}
	var data string
	if aid != "" {
		body, err := w.mail("GET", "/messages/"+w.str("message_id")+"/attachments/"+aid, nil, nil)
		if err != nil {
			return nil, err
		}
		var ok bool
		if data, ok = body["data"].(string); !ok {
			return nil, fmt.Errorf("google: missing attachment data")
		}
	} else {
		msg, err := w.message()
		if err != nil {
			return nil, err
		}
		found := false
		walkMIME(msg.Payload, func(p *gmailapi.MessagePart) {
			if p.PartId == part && p.Body.AttachmentId == "" {
				data = p.Body.Data
				found = true
			}
		})
		if !found {
			return nil, fmt.Errorf("%w: no inline attachment at part_id", ErrInvalidInput)
		}
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(data, "="))
	if err != nil {
		return nil, fmt.Errorf("google: invalid Gmail attachment encoding")
	}
	return encodedFile(b), nil
}

func checkDraft(w *workspaceCall) error {
	d, err := w.mail("GET", "/drafts/"+w.str("draft_id"), url.Values{"format": {"minimal"}}, nil)
	if err != nil {
		return err
	}
	msg, _ := d["message"].(object)
	if msg["id"] != w.str("expected_message_id") {
		return fmt.Errorf("google: the draft changed; review it again")
	}
	return nil
}

func sendOrDraft(mode string) func(*workspaceCall) (any, error) {
	return func(w *workspaceCall) (any, error) {
		var req SendEmailRequest
		data, _ := json.Marshal(w.fields("subject", "body", "html_body", "to", "cc", "bcc"))
		if json.Unmarshal(data, &req) != nil {
			return nil, ErrInvalidInput
		}
		for _, s := range slices.Concat(req.To, req.Cc, req.Bcc) {
			if _, err := mail.ParseAddress(s); err != nil || strings.ContainsAny(s, "\r\n") {
				return nil, ErrInvalidInput
			}
		}
		raw, err := composeMail(req, w.list("attachments"))
		if err != nil {
			return nil, err
		}
		msg := object{"raw": raw}
		if thread := w.str("thread_id"); thread != "" {
			msg["threadId"] = thread
		}
		if mode == "send" {
			return w.mail("POST", "/messages/send", nil, msg)
		}
		method, path := "POST", "/drafts"
		if mode == "update" {
			if err := checkDraft(w); err != nil {
				return nil, err
			}
			method, path = "PUT", path+"/"+w.str("draft_id")
		}
		return w.mail(method, path, nil, object{"message": msg})
	}
}

func composeMail(req SendEmailRequest, files []any) (string, error) {
	raw, err := buildRawMessage(req, nil)
	if err != nil || len(files) == 0 {
		return raw, err
	}
	base, _ := base64.RawURLEncoding.DecodeString(raw)
	headers, content, ok := strings.Cut(string(base), "\r\nContent-Type: ")
	if !ok {
		return "", ErrInvalidInput
	}
	kind, body, ok := strings.Cut(content, "\r\n\r\n")
	if !ok {
		return "", ErrInvalidInput
	}
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	buf.WriteString(headers + "\r\nContent-Type: multipart/mixed; boundary=\"" + writer.Boundary() + "\"\r\n\r\n")
	part, err := writer.CreatePart(textproto.MIMEHeader{"Content-Type": {kind}})
	if err != nil {
		return "", err
	}
	if _, err = part.Write([]byte(body)); err != nil {
		return "", err
	}
	remaining := 18 << 20
	for _, item := range files {
		f := item.(object)
		for k, v := range f {
			if k != "filename" && k != "data_base64" && k != "mime_type" {
				return "", ErrInvalidInput
			}
			if _, ok := v.(string); !ok {
				return "", ErrInvalidInput
			}
		}
		name, _ := f["filename"].(string)
		encoded, _ := f["data_base64"].(string)
		media, _ := f["mime_type"].(string)
		if media == "" {
			media = "application/octet-stream"
		}
		mt, _, err := mime.ParseMediaType(media)
		if err != nil || !strings.Contains(mt, "/") || strings.HasPrefix(mt, "multipart/") ||
			strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\r\n/\\") ||
			encoded == "" || len(encoded) > base64.StdEncoding.EncodedLen(remaining) {
			return "", ErrInvalidInput
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(data) > remaining {
			return "", ErrInvalidInput
		}
		remaining -= len(data)
		part, err = writer.CreatePart(textproto.MIMEHeader{"Content-Type": {mt}, "Content-Disposition": {mime.FormatMediaType("attachment", map[string]string{"filename": name})}, "Content-Transfer-Encoding": {"base64"}})
		if err != nil {
			return "", err
		}
		encoded = base64.StdEncoding.EncodeToString(data)
		for len(encoded) > 0 {
			n := min(len(encoded), 76)
			if _, err = fmt.Fprint(part, encoded[:n], "\r\n"); err != nil {
				return "", err
			}
			encoded = encoded[n:]
		}
	}
	if err = writer.Close(); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

func replyAll(w *workspaceCall) (any, error) {
	thread, err := w.client.gmail.Users.Threads.Get("me", w.str("thread_id")).Format("metadata").
		MetadataHeaders("From", "To", "Cc", "Reply-To", "Message-ID", "References", "Subject").Context(w.ctx).Do()
	if err != nil {
		return nil, mailReadError(err)
	}
	if len(thread.Messages) == 0 {
		return nil, ErrInvalidInput
	}
	last := thread.Messages[len(thread.Messages)-1]
	if last == nil || last.Payload == nil {
		return nil, ErrInvalidInput
	}
	h := mailHeaders(last)
	var addresses []string
	seen := map[string]bool{strings.ToLower(w.client.email): true}
	for _, raw := range []string{firstNonEmpty(h["Reply-To"], h["From"]), h["To"], h["Cc"]} {
		if raw == "" {
			continue
		}
		list, err := mail.ParseAddressList(raw)
		if err != nil {
			return nil, fmt.Errorf("google: unable to parse reply-all recipients")
		}
		for _, a := range list {
			key := strings.ToLower(a.Address)
			if !seen[key] {
				addresses = append(addresses, key)
				seen[key] = true
			}
		}
	}
	if len(addresses) == 0 || h["Message-Id"] == "" {
		return nil, ErrInvalidInput
	}
	approved := w.list("confirmed_recipients")
	if approved == nil {
		return object{"sent": false, "recipients": addresses, "message_id": last.Id}, nil
	}
	if len(addresses) != len(approved) {
		return nil, ErrInvalidInput
	}
	for i, s := range addresses {
		if approved[i] != s {
			return nil, fmt.Errorf("%w: recipients differ from preview", ErrInvalidInput)
		}
	}
	raw, err := buildRawMessage(SendEmailRequest{To: addresses[:1], Cc: addresses[1:], Subject: ensureSubjectPrefix(h["Subject"], "Re:"), Body: w.str("body")},
		map[string]string{"In-Reply-To": h["Message-Id"], "References": strings.TrimSpace(h["References"] + " " + h["Message-Id"])})
	if err != nil {
		return nil, err
	}
	return w.mail("POST", "/messages/send", nil, object{"threadId": w.str("thread_id"), "raw": raw})
}
