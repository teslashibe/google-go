package mcp

import (
	"context"
	"strings"

	google "github.com/teslashibe/google-go"
	"github.com/teslashibe/mcptool"
)

type driveListInput struct {
	Account string `json:"account" jsonschema:"description=account alias or email,required"`
	Query   string `json:"query,omitempty" jsonschema:"description=Drive query syntax (defaults to non-trashed files)"`
	Limit   int    `json:"limit,omitempty" jsonschema:"description=files per page,minimum=1,maximum=200,default=30"`
	Cursor  string `json:"cursor,omitempty" jsonschema:"description=opaque next_cursor from prior call"`
}

type driveReadInput struct {
	Account    string `json:"account" jsonschema:"description=account alias or email,required"`
	FileID     string `json:"file_id" jsonschema:"description=Drive file ID to read,required"`
	ExportMIME string `json:"export_mime,omitempty" jsonschema:"description=export MIME for Google-native files (e.g. text/plain,text/csv)"`
	MaxBytes   int    `json:"max_bytes,omitempty" jsonschema:"description=max bytes to return,minimum=1,maximum=1048576,default=524288"`
}

type driveCreateInput struct {
	Account     string   `json:"account" jsonschema:"description=account alias or email,required"`
	Name        string   `json:"name" jsonschema:"description=file name to create,required"`
	MimeType    string   `json:"mime_type,omitempty" jsonschema:"description=optional file MIME type"`
	Content     string   `json:"content,omitempty" jsonschema:"description=file text content"`
	Parents     []string `json:"parents,omitempty" jsonschema:"description=optional parent folder IDs"`
	AsGoogleDoc bool     `json:"as_google_doc,omitempty" jsonschema:"description=create as Google Doc type (conversion)"`
}

type driveUpdateInput struct {
	Account  string `json:"account" jsonschema:"description=account alias or email,required"`
	FileID   string `json:"file_id" jsonschema:"description=Drive file ID to update,required"`
	Name     string `json:"name,omitempty" jsonschema:"description=new file name"`
	MimeType string `json:"mime_type,omitempty" jsonschema:"description=new MIME type"`
	Content  string `json:"content,omitempty" jsonschema:"description=replacement file content"`
}

type driveMetadataInput struct {
	Account string `json:"account" jsonschema:"description=account alias or email,required"`
	FileID  string `json:"file_id" jsonschema:"description=Drive file ID,required"`
}

type driveDeleteInput struct {
	Account   string `json:"account" jsonschema:"description=account alias or email,required"`
	FileID    string `json:"file_id" jsonschema:"description=Drive file ID to delete,required"`
	Permanent bool   `json:"permanent,omitempty" jsonschema:"description=permanently delete instead of moving to trash; irreversible"`
}

type driveShareInput struct {
	Account               string `json:"account" jsonschema:"description=account alias or email,required"`
	FileID                string `json:"file_id" jsonschema:"description=Drive file or folder ID to share,required"`
	Role                  string `json:"role,omitempty" jsonschema:"description=access role to grant (reader or commenter or writer or fileOrganizer or organizer),enum=reader,enum=commenter,enum=writer,enum=fileOrganizer,enum=organizer,default=reader"`
	Type                  string `json:"type,omitempty" jsonschema:"description=an email defaults to user and a domain defaults to domain; specify group or anyone explicitly,enum=user,enum=group,enum=domain,enum=anyone"`
	EmailAddress          string `json:"email_address,omitempty" jsonschema:"description=recipient user or group email address"`
	Domain                string `json:"domain,omitempty" jsonschema:"description=Google Workspace domain for domain-wide shares"`
	AllowFileDiscovery    bool   `json:"allow_file_discovery,omitempty" jsonschema:"description=whether domain or anyone permissions allow search discovery"`
	SendNotificationEmail *bool  `json:"send_notification_email,omitempty" jsonschema:"description=whether to send a notification email for user or group shares"`
	EmailMessage          string `json:"email_message,omitempty" jsonschema:"description=optional message included in the notification email"`
}

type driveCommentCreateInput struct {
	Account string `json:"account" jsonschema:"description=account alias or email,required"`
	FileID  string `json:"file_id" jsonschema:"description=Drive file ID including a Google Doc ID,required"`
	Content string `json:"content" jsonschema:"description=plain-text document-level comment,required"`
}

type driveCommentsListInput struct {
	Account        string `json:"account" jsonschema:"description=account alias or email,required"`
	FileID         string `json:"file_id" jsonschema:"description=Drive file ID including a Google Doc ID,required"`
	Limit          int    `json:"limit,omitempty" jsonschema:"description=comments per page,minimum=1,maximum=100,default=50"`
	Cursor         string `json:"cursor,omitempty" jsonschema:"description=opaque next_cursor from prior call"`
	IncludeDeleted bool   `json:"include_deleted,omitempty" jsonschema:"description=include deleted comments without their original content"`
}

type driveUnifiedSearchInput struct {
	Query string `json:"query,omitempty" jsonschema:"description=Drive query syntax across all accounts"`
	Limit int    `json:"limit,omitempty" jsonschema:"description=max merged results,minimum=1,maximum=300,default=30"`
}

func driveList(ctx context.Context, m *google.Manager, in driveListInput) (any, error) {
	res, err := m.ListDriveFiles(ctx, in.Account, in.Query, in.Limit, in.Cursor)
	if err != nil {
		return nil, err
	}
	return mcptool.PageOf(res.Items, res.NextCursor, in.Limit), nil
}

func driveRead(ctx context.Context, m *google.Manager, in driveReadInput) (any, error) {
	return m.ReadDriveFile(ctx, in.Account, in.FileID, in.ExportMIME, in.MaxBytes)
}

func driveCreate(ctx context.Context, m *google.Manager, in driveCreateInput) (any, error) {
	return m.CreateDriveFile(ctx, in.Account, google.DriveWriteRequest{
		Name:        in.Name,
		MimeType:    in.MimeType,
		Content:     in.Content,
		Parents:     in.Parents,
		AsGoogleDoc: in.AsGoogleDoc,
	})
}

func driveUpdate(ctx context.Context, m *google.Manager, in driveUpdateInput) (any, error) {
	return m.UpdateDriveFile(ctx, in.Account, in.FileID, google.DriveUpdateRequest{
		Name:     in.Name,
		MimeType: in.MimeType,
		Content:  in.Content,
	})
}

func driveDelete(ctx context.Context, m *google.Manager, in driveDeleteInput) (any, error) {
	if strings.TrimSpace(in.Account) == "" {
		return nil, google.ErrInvalidInput
	}
	if !in.Permanent {
		return m.RunWorkspace(ctx, "google_drive_trash", map[string]any{"account": in.Account, "file_id": in.FileID})
	}
	if err := m.DeleteDriveFile(ctx, in.Account, in.FileID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "file_id": in.FileID}, nil
}

func driveShare(ctx context.Context, m *google.Manager, in driveShareInput) (any, error) {
	if strings.TrimSpace(in.Account) == "" {
		return nil, google.ErrInvalidInput
	}
	return m.ShareDriveFile(ctx, in.Account, in.FileID, google.DriveShareRequest{
		Type:                  in.Type,
		Role:                  in.Role,
		EmailAddress:          in.EmailAddress,
		Domain:                in.Domain,
		AllowFileDiscovery:    in.AllowFileDiscovery,
		SendNotificationEmail: in.SendNotificationEmail,
		EmailMessage:          in.EmailMessage,
	})
}

func driveCommentCreate(ctx context.Context, m *google.Manager, in driveCommentCreateInput) (any, error) {
	return m.CreateDriveComment(ctx, in.Account, in.FileID, in.Content)
}

func driveCommentsList(ctx context.Context, m *google.Manager, in driveCommentsListInput) (any, error) {
	res, err := m.ListDriveComments(ctx, in.Account, in.FileID, in.Limit, in.Cursor, in.IncludeDeleted)
	if err != nil {
		return nil, err
	}
	return mcptool.PageOf(res.Items, res.NextCursor, in.Limit), nil
}

func driveUnifiedSearch(ctx context.Context, m *google.Manager, in driveUnifiedSearchInput) (any, error) {
	return m.UnifiedDriveSearch(ctx, in.Query, in.Limit)
}

var driveTools = []mcptool.Tool{
	mcptool.Define[*google.Manager, driveMetadataInput](
		"google_drive_get_metadata", "Read Drive file metadata and parents without downloading the file", "GetDriveFile",
		func(ctx context.Context, m *google.Manager, in driveMetadataInput) (any, error) {
			if strings.TrimSpace(in.Account) == "" {
				return nil, google.ErrInvalidInput
			}
			return m.GetDriveFile(ctx, in.Account, in.FileID)
		},
	),
	mcptool.Define[*google.Manager, driveListInput](
		"google_drive_list",
		"List Drive files for one account",
		"ListDriveFiles",
		driveList,
	),
	mcptool.Define[*google.Manager, driveReadInput](
		"google_drive_read",
		"Read one Drive file (or export Google-native content)",
		"ReadDriveFile",
		driveRead,
	),
	mcptool.Define[*google.Manager, driveCreateInput](
		"google_drive_create",
		"Create a Drive file with optional content",
		"CreateDriveFile",
		driveCreate,
	),
	mcptool.Define[*google.Manager, driveUpdateInput](
		"google_drive_update",
		"Update Drive file metadata or content",
		"UpdateDriveFile",
		driveUpdate,
	),
	mcptool.Define[*google.Manager, driveDeleteInput](
		"google_drive_delete",
		"Move a Drive file to trash by default; permanent=true deletes it irreversibly",
		"DeleteDriveFile",
		driveDelete,
	),
	mcptool.Define[*google.Manager, driveShareInput](
		"google_drive_share",
		"Share a Drive file or folder with a user, group, domain, or anyone with the link",
		"ShareDriveFile",
		driveShare,
	),
	mcptool.Define[*google.Manager, driveCommentCreateInput](
		"google_drive_comment_create",
		"Add a document-level comment to a Drive file or Google Doc",
		"CreateDriveComment",
		driveCommentCreate,
	),
	mcptool.Define[*google.Manager, driveCommentsListInput](
		"google_drive_comments_list",
		"List comments on a Drive file or Google Doc",
		"ListDriveComments",
		driveCommentsList,
	),
	mcptool.Define[*google.Manager, driveUnifiedSearchInput](
		"google_drive_unified_search",
		"Search Drive files across all authenticated accounts",
		"UnifiedDriveSearch",
		driveUnifiedSearch,
	),
}
