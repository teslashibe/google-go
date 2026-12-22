package google

import (
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	driveapi "google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
)

const driveHost = "https://www.googleapis.com"
const driveRoot = "/drive/v3"
const driveFields = "id,name,parents,mimeType,modifiedTime,size,trashed,webViewLink"

func (w *workspaceCall) drive(method, path string, q url.Values, body object) (object, error) {
	if q == nil {
		q = url.Values{}
	}
	if strings.HasPrefix(path, "/changes") || strings.HasPrefix(path, "/files/") && !strings.Contains(path, "/revisions") {
		q.Set("supportsAllDrives", "true")
	}
	return w.request(method, driveHost, driveRoot+path, q, body)
}

func (w *workspaceCall) filePath() string { return "/files/" + w.str("file_id") }

func fileOperations() []operation {
	file, perm, drive := id("file_id"), id("permission_id"), id("drive_id")
	name := text("name", "New display name")
	role := choice("role", "reader", "commenter", "writer", "fileOrganizer", "organizer")
	parent := id("parent_id")
	permissionFields := "id,role,type,emailAddress,displayName,domain,allowFileDiscovery,expirationTime,permissionDetails"
	ops := []operation{
		readOp("drive_permissions_list", "List file access, including inherited permissions and link discovery", paged(file), func(w *workspaceCall) (any, error) {
			q := w.page("pageSize")
			q.Set("fields", "nextPageToken,permissions("+permissionFields+")")
			return w.drive("GET", w.filePath()+"/permissions", q, nil)
		}),
		writeOp("drive_permission_update", "Change an existing Drive permission role without transferring ownership", []argument{file, perm, role}, func(w *workspaceCall) (any, error) {
			return w.drive("PATCH", w.filePath()+"/permissions/"+w.str("permission_id"), url.Values{"fields": {permissionFields}}, w.fields("role"))
		}),
		writeOp("drive_permission_revoke", "Revoke one Drive permission by permission ID", []argument{file, perm}, func(w *workspaceCall) (any, error) {
			return w.drive("DELETE", w.filePath()+"/permissions/"+w.str("permission_id"), nil, nil)
		}),
		writeOp("drive_move", "Move a file from a known parent folder into another folder", []argument{file, id("from_parent_id"), parent}, func(w *workspaceCall) (any, error) {
			if w.str("from_parent_id") == w.str("parent_id") {
				return nil, ErrInvalidInput
			}
			q := url.Values{"fields": {driveFields}, "addParents": {w.str("parent_id")}, "removeParents": {w.str("from_parent_id")}}
			return w.drive("PATCH", w.filePath(), q, object{})
		}),
		writeOp("drive_copy", "Copy a Drive file with an optional new name and destination folder", []argument{file, optional(name), optional(parent)}, func(w *workspaceCall) (any, error) {
			b := w.fields("name")
			if p := w.str("parent_id"); p != "" {
				b["parents"] = []string{p}
			}
			return w.drive("POST", w.filePath()+"/copy", url.Values{"fields": {driveFields}}, b)
		}),
		readOp("drive_revisions_list", "List revisions, timestamps and sizes for a file", paged(file), func(w *workspaceCall) (any, error) {
			q := w.page("pageSize")
			q.Set("fields", "nextPageToken,revisions(id,mimeType,modifiedTime,size,keepForever,originalFilename)")
			return w.drive("GET", w.filePath()+"/revisions", q, nil)
		}),
		readOp("drive_revision_get", "Read one revision's metadata and available exports", []argument{file, id("revision_id")}, func(w *workspaceCall) (any, error) {
			return w.drive("GET", w.filePath()+"/revisions/"+w.str("revision_id"), url.Values{"fields": {"id,mimeType,modifiedTime,size,keepForever,originalFilename,exportLinks"}}, nil)
		}),
		readOp("drive_download", "Download a binary file in byte ranges, or export a Google file as base64", []argument{file,
			optional(number("offset", "First byte of a binary file", 0, 1<<52)), optional(number("length", "Bytes per chunk; default 1 MiB", 1, 8<<20)), optional(text("export_mime", "Export a Google file in this MIME type; no ranges"))}, driveDownload),
		writeOp("drive_upload", "Upload a new binary Drive file from standard base64, up to 20 MiB", []argument{name, optional(parent), text("mime_type", "Source MIME type"), text("data_base64", "Standard base64 content")}, driveUpload),
		readOp("drive_changes_start", "Get a starting token for Drive change tracking", []argument{optional(drive)}, func(w *workspaceCall) (any, error) {
			q := url.Values{}
			if d := w.str("drive_id"); d != "" {
				q.Set("driveId", d)
			}
			return w.drive("GET", "/changes/startPageToken", q, nil)
		}),
		readOp("drive_changes_list", "Read changes since a startPageToken, nextPageToken or newStartPageToken", []argument{text("cursor", "Drive change token"), optional(drive), optional(number("limit", "Changes per page", 1, 100))}, func(w *workspaceCall) (any, error) {
			q := w.page("pageSize")
			q.Set("includeItemsFromAllDrives", "true")
			q.Set("fields", "nextPageToken,newStartPageToken,changes(changeType,time,removed,fileId,driveId,file("+driveFields+"))")
			if d := w.str("drive_id"); d != "" {
				q.Set("driveId", d)
			}
			return w.drive("GET", "/changes", q, nil)
		}),
		readOp("drive_shared_drives_list", "List shared drives accessible to this account", paged(), func(w *workspaceCall) (any, error) {
			return w.drive("GET", "/drives", w.page("pageSize"), nil)
		}),
		writeOp("drive_shared_drive_create", "Create a shared drive with a unique request ID", []argument{name, id("request_id")}, func(w *workspaceCall) (any, error) {
			return w.drive("POST", "/drives", url.Values{"requestId": {w.str("request_id")}}, w.fields("name"))
		}),
		writeOp("drive_shared_drive_rename", "Rename a shared drive", []argument{drive, name}, func(w *workspaceCall) (any, error) {
			return w.drive("PATCH", "/drives/"+w.str("drive_id"), nil, w.fields("name"))
		}),
		writeOp("drive_shared_drive_delete", "Delete an empty shared drive", []argument{drive}, func(w *workspaceCall) (any, error) {
			return w.drive("DELETE", "/drives/"+w.str("drive_id"), nil, nil)
		}),
		readOp("drive_activity_query", "Read activity on a Drive item or under a folder", paged(optional(file), optional(id("ancestor_id")), optional(text("filter", "Drive Activity time or detail filter"))), func(w *workspaceCall) (any, error) {
			b := w.fields("filter")
			if f := w.str("file_id"); f != "" {
				b["itemName"] = "items/" + f
			}
			if a := w.str("ancestor_id"); a != "" {
				if b["itemName"] != nil {
					return nil, ErrInvalidInput
				}
				b["ancestorName"] = "items/" + a
			}
			if n := w.input["limit"]; n != nil {
				b["pageSize"] = n
			}
			if p := w.str("cursor"); p != "" {
				b["pageToken"] = p
			}
			return w.request("POST", "https://driveactivity.googleapis.com", "/v2/activity:query", nil, b)
		}),
	}
	for _, action := range []string{"trash", "restore"} {
		desc := "Move a file to the trash"
		if action == "restore" {
			desc = "Restore a trashed file"
		}
		ops = append(ops, writeOp("drive_"+action, desc, []argument{file}, func(w *workspaceCall) (any, error) {
			return w.drive("PATCH", w.filePath(), url.Values{"fields": {driveFields}}, object{"trashed": action == "trash"})
		}))
	}
	return ops
}

func encodedFile(data []byte) object {
	return object{"size": len(data), "data_base64": base64.StdEncoding.EncodeToString(data)}
}

func driveUpload(w *workspaceCall) (any, error) {
	s := w.str("data_base64")
	const limit = 20 << 20
	if len(s) > base64.StdEncoding.EncodedLen(limit) {
		return nil, ErrInvalidInput
	}
	mt, _, err := mime.ParseMediaType(w.str("mime_type"))
	if err != nil || !strings.Contains(mt, "/") || strings.HasPrefix(mt, "application/vnd.google-apps.") {
		return nil, ErrInvalidInput
	}
	// Reject corrupt input before starting a streaming upload.
	n, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding, strings.NewReader(s)))
	if err != nil || n > limit || n == 0 {
		return nil, ErrInvalidInput
	}
	meta := &driveapi.File{Name: w.str("name"), MimeType: mt}
	if parent := w.str("parent_id"); parent != "" {
		meta.Parents = []string{parent}
	}
	reader := base64.NewDecoder(base64.StdEncoding, strings.NewReader(s))
	f, err := w.client.drive.Files.Create(meta).Media(reader, googleapi.ContentType(mt), googleapi.ChunkSize(0)).
		SupportsAllDrives(true).Fields(driveFields).Context(w.ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("google: upload failed; check the destination before retrying")
	}
	return f, nil
}

func driveDownload(w *workspaceCall) (any, error) {
	if mt := w.str("export_mime"); mt != "" {
		if w.input["offset"] != nil || w.input["length"] != nil {
			return nil, ErrInvalidInput
		}
		return exportDrive(w, w.str("file_id"), mt)
	}
	var start int64
	length := int64(1 << 20)
	if v, ok := w.input["offset"].(float64); ok {
		start = int64(v)
	}
	if v, ok := w.input["length"].(float64); ok {
		length = int64(v)
	}
	path := driveRoot + w.filePath() + "?alt=media&supportsAllDrives=true"
	req, err := http.NewRequestWithContext(w.ctx, "GET", w.endpoint(driveHost, path), nil)
	if err != nil {
		return nil, ErrInvalidInput
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, start+length-1))
	res, err := mediaRequest(w, req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var end, total int64
	if res.StatusCode == 206 {
		var first int64
		_, err = fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-%d/%d", &first, &end, &total)
		if err != nil || first != start || end < start || end >= total || end-start >= length {
			return nil, fmt.Errorf("google: invalid byte range response")
		}
	} else if start != 0 {
		return nil, fmt.Errorf("google: server ignored the requested offset")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, length+1))
	if err != nil || int64(len(b)) > length || res.StatusCode == 206 && int64(len(b)) != end-start+1 {
		return nil, fmt.Errorf("google: incomplete or oversized file chunk")
	}
	out := encodedFile(b)
	out["offset"] = start
	if res.StatusCode == 206 && end+1 < total {
		out["next_offset"] = end + 1
	}
	return out, nil
}

func mediaRequest(w *workspaceCall, req *http.Request) (*http.Response, error) {
	client := *w.client.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: download failed")
	}
	if res.StatusCode != 200 && res.StatusCode != 206 {
		defer res.Body.Close()
		return nil, workspaceHTTPError(res)
	}
	return res, nil
}

func exportDrive(w *workspaceCall, file, mt string) (any, error) {
	path := driveRoot + "/files/" + file + "/export?mimeType=" + url.QueryEscape(mt)
	req, err := http.NewRequestWithContext(w.ctx, "GET", w.endpoint(driveHost, path), nil)
	if err != nil {
		return nil, ErrInvalidInput
	}
	res, err := mediaRequest(w, req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	const max = 10 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil || len(b) > max || res.StatusCode != 200 {
		return nil, fmt.Errorf("google: export incomplete or exceeds %d bytes", max)
	}
	return encodedFile(b), nil
}
