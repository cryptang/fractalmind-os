//go:build darwin && cgo

package localruntime

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework ApplicationServices -framework CoreFoundation

#include <stddef.h>
#include <stdlib.h>

typedef struct {
	int has_conv;
	int conv_selected;
	int sidebar_conv_count;
	int has_sidebar_toggle;
	int busy;
	int has_composer;
	int composer_non_empty;
	int has_send_enabled;
} GeminiUIStateC;

int geminiAXIsTrusted(void);
int geminiFindPID(const char *bundleID);
int geminiWindowCount(int pid);
int geminiInspectWindow(int pid, const char *sessionID, GeminiUIStateC *out);
int geminiPressIdentifier(int pid, const char *identifier);
int geminiSetComposer(int pid, const char *utf8Bytes, size_t byteLen);
int geminiComposerEmpty(int pid);
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

type darwinGeminiUIBackend struct{}

func defaultGeminiUIBackend() geminiUIBackend {
	return darwinGeminiUIBackend{}
}

func (darwinGeminiUIBackend) CheckTrusted() error {
	if C.geminiAXIsTrusted() == 0 {
		return errors.New("macOS Accessibility permission is required for geminiApp (grant Accessibility to fractalbot in System Settings -> Privacy & Security -> Accessibility)")
	}
	return nil
}

func (darwinGeminiUIBackend) FindPID(bundleID string) (int, error) {
	cBundle := C.CString(bundleID)
	defer C.free(unsafe.Pointer(cBundle))
	return int(C.geminiFindPID(cBundle)), nil
}

func (darwinGeminiUIBackend) WindowCount(pid int) int {
	return int(C.geminiWindowCount(C.int(pid)))
}

func (darwinGeminiUIBackend) Inspect(pid int, session string) (geminiUIState, error) {
	cSession := C.CString(session)
	defer C.free(unsafe.Pointer(cSession))
	var raw C.GeminiUIStateC
	if rc := C.geminiInspectWindow(C.int(pid), cSession, &raw); rc != 0 {
		return geminiUIState{}, fmt.Errorf("accessibility inspection failed (code %d)", int(rc))
	}
	return geminiUIState{
		HasConversation:  raw.has_conv != 0,
		ConvSelected:     raw.conv_selected != 0,
		SidebarConvCount: int(raw.sidebar_conv_count),
		HasSidebarToggle: raw.has_sidebar_toggle != 0,
		Busy:             raw.busy != 0,
		HasComposer:      raw.has_composer != 0,
		ComposerNonEmpty: raw.composer_non_empty != 0,
		HasSendEnabled:   raw.has_send_enabled != 0,
	}, nil
}

func (darwinGeminiUIBackend) PressByIdentifier(pid int, identifier string) error {
	cID := C.CString(identifier)
	defer C.free(unsafe.Pointer(cID))
	if rc := C.geminiPressIdentifier(C.int(pid), cID); rc != 0 {
		return fmt.Errorf("element %q was not found (code %d)", identifier, int(rc))
	}
	return nil
}

func (darwinGeminiUIBackend) SetComposerValue(pid int, prompt string) error {
	var ptr unsafe.Pointer
	if len(prompt) > 0 {
		ptr = C.CBytes([]byte(prompt))
		defer C.free(ptr)
	}
	rc := C.geminiSetComposer(C.int(pid), (*C.char)(ptr), C.size_t(len(prompt)))
	switch int(rc) {
	case 0:
		return nil
	case -1:
		return errors.New("Gemini app has no open window")
	case -2:
		return errors.New("Gemini prompt composer was not found")
	case -3:
		return errors.New("failed to encode prompt text")
	case -4:
		return errors.New("AXUIElementSetAttributeValue rejected composer update")
	case -5:
		return errors.New("composer value did not match after write")
	default:
		return fmt.Errorf("composer write failed (code %d)", int(rc))
	}
}

func (darwinGeminiUIBackend) ComposerIsEmpty(pid int) (bool, error) {
	rc := int(C.geminiComposerEmpty(C.int(pid)))
	if rc < 0 {
		return false, fmt.Errorf("composer check failed (code %d)", rc)
	}
	return rc != 0, nil
}
