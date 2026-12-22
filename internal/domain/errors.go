package domain

import (
	"errors"
	"slices"
	"strings"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")

	// ErrStaleRevision means the edit was based on an old revision; the caller gets the current draft
	// and resends, so no keystroke is lost.
	ErrStaleRevision = errors.New("stale revision")

	// ErrNotAllowed marks an operation the current state forbids, as opposed to one that is
	// merely malformed — the UI phrases the two differently.
	ErrNotAllowed = errors.New("not allowed")

	// ErrUnreadable marks a body that is not written in any notation the inspector reads. It is an
	// answer and not a failure: most bodies are text, and text has no positions to inspect.
	ErrUnreadable = errors.New("not a readable document")
)

type Code string

const (
	CodeNotFound           Code = "notFound"
	CodeNotAllowed         Code = "notAllowed"
	CodeConflict           Code = "conflict"
	CodeStaleRevision      Code = "staleRevision"
	CodeNameEmpty          Code = "nameEmpty"
	CodeDomainEmpty        Code = "domainEmpty"
	CodeNameTooLong        Code = "nameTooLong"
	CodeNameTaken          Code = "nameTaken"
	CodeDescriptionTooLong Code = "descriptionTooLong"
	CodeFileMissing        Code = "fileMissing"
	CodeFileUnreadable     Code = "fileUnreadable"
	CodeFileTooLarge       Code = "fileTooLarge"
	CodeBadCertificate     Code = "badCertificate"
	CodeBadCertificateHost Code = "badCertificateHost"
	// What keeps a client certificate from being shown to the host in the args. The file is never
	// named: a record of the request can travel to other devices, and its path is this one's.
	CodeClientCertificateFile       Code = "clientCertificateFile"
	CodeClientCertificateFormat     Code = "clientCertificateFormat"
	CodeClientCertificatePassphrase Code = "clientCertificatePassphrase"
	CodeClientCertificateKey        Code = "clientCertificateKey"
	// What stops an exchange on the network. The record keeps the code, and the raw error beside it.
	CodeRequestFailed        Code = "requestFailed"
	CodeConnectionRefused    Code = "connectionRefused"
	CodeConnectionClosed     Code = "connectionClosed"
	CodeHostNotFound         Code = "hostNotFound"
	CodeTimedOut             Code = "timedOut"
	CodeInvalidAddress       Code = "invalidAddress"
	CodeGraphQLVariables     Code = "graphqlVariables"
	CodeTooManyRedirects     Code = "tooManyRedirects"
	CodeProxyFailed          Code = "proxyFailed"
	CodeTLSFailed            Code = "tlsFailed"
	CodeCertificateUntrusted Code = "certificateUntrusted"
	CodeCertificateExpired   Code = "certificateExpired"
	CodeCertificateWrongHost Code = "certificateWrongHost"
	CodeNotEventStream       Code = "notEventStream"
	CodeTokenFailed          Code = "tokenFailed"
	// CodeUnknownVariable is an address with a name nothing answers, stopped before it is sent.
	CodeUnknownVariable      Code = "unknownVariable"
	CodeNoReflection         Code = "noReflection"
	CodeNoServices           Code = "noServices"
	CodeNotJSON              Code = "notJson"
	CodeNotPostman           Code = "notPostmanCollection"
	CodeNotSchemo            Code = "notSchemoCollection"
	CodeNotOpenAPI           Code = "notOpenAPI"
	CodeNotInsomnia          Code = "notInsomniaExport"
	CodeNotHAR               Code = "notHAR"
	CodeNotCommand           Code = "notCommand"
	CodeURLUnreachable       Code = "urlUnreachable"
	CodeNothingToImport      Code = "nothingToImport"
	CodeImportExpired        Code = "importExpired"
	CodeSpecNotLinked        Code = "specNotLinked"
	CodeSkippedCookieJar     Code = "skippedCookieJar"
	CodeSkippedExternalRef   Code = "skippedExternalRef"
	CodeSkippedBase64Body    Code = "skippedBase64Body"
	CodeSkippedBinaryFile    Code = "skippedBinaryFile"
	CodeSkippedSecretValue   Code = "skippedSecretValue"
	CodeSkippedAuthScheme    Code = "skippedAuthScheme"
	CodeSkippedTemplateTag   Code = "skippedTemplateTag"
	CodeSkippedVariableClash Code = "skippedVariableClash"
	CodeSkippedCommand       Code = "skippedCommand"
	CodeSkippedRequestKind   Code = "skippedRequestKind"
	CodeRunInProgress        Code = "runInProgress"
	CodeNodeHasNoRequests    Code = "nodeHasNoRequests"
	CodeNoEnvironment        Code = "noEnvironment"
	CodeUnknownField         Code = "unknownField"
	CodeUnknownFormat        Code = "unknownFormat"
	CodeExportProtocol       Code = "exportProtocol"
	CodeUnknownList          Code = "unknownList"
	CodeLiveRequest          Code = "liveRequest"
	CodeDraftWithoutID       Code = "draftWithoutId"
	CodeIntoItself           Code = "intoItself"
	CodeUnknownTheme         Code = "unknownTheme"
	CodeUnknownLanguage      Code = "unknownLanguage"
	CodeUnknownListSide      Code = "unknownListSide"
	CodeUnknownRetention     Code = "unknownRetention"
	CodeUnknownChannel       Code = "unknownUpdateChannel"
	CodeUnknownShortcut      Code = "unknownShortcut"
	CodeUnknownProxyMode     Code = "unknownProxyMode"
	CodeUnknownHTTPVersion   Code = "unknownHttpVersion"
	CodeUnknownProxyProtocol Code = "unknownProxyProtocol"
	CodeBadProxyAddress      Code = "badProxyAddress"
	CodeNoVersion            Code = "noVersion"
	CodeUpdateFromImage      Code = "updateFromImage"
	CodeUpdateReadOnly       Code = "updateReadOnly"
	CodeDevBuild             Code = "devBuild"
	CodeWorkspacePermanent   Code = "workspacePermanent"
	CodeWorkspaceMissing     Code = "workspaceMissing"
	CodeMemberExists         Code = "memberExists"
	CodeFeatureRequired      Code = "featureRequired"
	CodeWorkspacePersonal    Code = "workspacePersonal"
	CodeWorkspaceHasMembers  Code = "workspaceHasMembers"
	CodeVariableSecret       Code = "variableSecret"
	CodeEnvironmentReadOnly  Code = "environmentReadOnly"
	CodeWorkspaceReadOnly    Code = "workspaceReadOnly"
	CodeVariableMissing      Code = "variableMissing"
	CodeValueMasked          Code = "valueMasked"
	CodeNotSignedIn          Code = "notSignedIn"
	CodeServerUnreachable    Code = "serverUnreachable"
	CodeSessionEnded         Code = "sessionEnded"
	CodeServerRefused        Code = "serverRefused"
	CodeSignInFailed         Code = "signInFailed"

	// What a collection this device will not publish is refused with: a page carries the author's
	// words to strangers, so what is drawn on it is held to what a page can say.
	CodeTextTooLong         Code = "textTooLong"
	CodeURLTooLong          Code = "urlTooLong"
	CodeURLControlChar      Code = "urlControlChar"
	CodeFoldersTooDeep      Code = "foldersTooDeep"
	CodeTooManyItems        Code = "tooManyItems"
	CodeMethodUnsupported   Code = "methodUnsupported"
	CodeProtocolUnsupported Code = "protocolUnsupported"
	CodeBodyTypeUnsupported Code = "bodyTypeUnsupported"
	CodeFieldsCut           Code = "fieldsCut"
	CodeStatusOutOfRange    Code = "statusOutOfRange"
	// CodePasswordInvalid is a password that is not one a page can stand behind. The bounds travel
	// with it, and they are the server's: this side refuses what the server would, before it is sent.
	CodePasswordInvalid Code = "passwordInvalid"
	// CodeSnapshotVersion is a page's document written by a build this one does not read. It is the
	// refusal the server makes of the same bytes, made here because they are already in hand.
	CodeSnapshotVersion Code = "snapshotVersion"
)

type Args map[string]string

type Failure struct {
	Code Code `json:"code"`
	Args Args `json:"args,omitempty"`

	sentinel error
}

func (f *Failure) Error() string {
	if len(f.Args) == 0 {
		return string(f.Code)
	}
	keys := make([]string, 0, len(f.Args))
	for key := range f.Args {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+f.Args[key])
	}
	return string(f.Code) + "(" + strings.Join(parts, ", ") + ")"
}

func (f *Failure) Unwrap() error { return f.sentinel }

func Refuse(code Code, sentinel error, args Args) error {
	return &Failure{Code: code, Args: args, sentinel: sentinel}
}

func AsFailure(err error) *Failure {
	failure, _ := errors.AsType[*Failure](err)
	return failure
}

// FailureOf converts an error into a Failure: the code and the values its sentence needs. An error
// that is not ours never reached a server, so the caller supplies fallback.
func FailureOf(err error, fallback Code) *Failure {
	if failure := AsFailure(err); failure != nil {
		return failure
	}
	return &Failure{Code: fallback}
}

var sentinelCodes = []struct {
	err  error
	code Code
}{
	{ErrNotFound, CodeNotFound},
	{ErrNotAllowed, CodeNotAllowed},
	{ErrConflict, CodeConflict},
	{ErrStaleRevision, CodeStaleRevision},
}

func CodeOf(err error) Code {
	if failure := AsFailure(err); failure != nil {
		return failure.Code
	}
	for _, entry := range sentinelCodes {
		if errors.Is(err, entry.err) {
			return entry.code
		}
	}
	return ""
}

// Notifier is where a feature publishes what the window should be told: a topic and a payload. It
// is declared once here instead of in each feature that needs one.
type Notifier interface {
	Publish(topic string, payload any)
}

// TopicChanged is the one refresh event: Kind changed, in Workspace when it has one. Windows reload
// instead of reading payloads.
const TopicChanged = "changed"

type Changed struct {
	Kind      string `json:"kind"`
	Workspace string `json:"workspace,omitempty"`
}
