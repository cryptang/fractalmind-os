//go:build darwin && cgo

#import <AppKit/AppKit.h>
#import <ApplicationServices/ApplicationServices.h>
#import <CoreFoundation/CoreFoundation.h>
#include <stddef.h>
#include <string.h>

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

static const int kMaxAXDepth = 24;
static const int kMaxAXNodes = 25000;

static CFTypeRef copyAXAttr(AXUIElementRef el, CFStringRef attr) {
	CFTypeRef val = NULL;
	if (AXUIElementCopyAttributeValue(el, attr, &val) == kAXErrorSuccess) {
		return val;
	}
	return NULL;
}

static NSString *copyAXString(AXUIElementRef el, CFStringRef attr) {
	CFTypeRef val = copyAXAttr(el, attr);
	if (!val) {
		return nil;
	}
	NSString *result = nil;
	if (CFGetTypeID(val) == CFStringGetTypeID()) {
		result = [(__bridge NSString *)val copy];
	}
	CFRelease(val);
	return result;
}

static BOOL readAXBool(AXUIElementRef el, CFStringRef attr, BOOL fallback) {
	CFTypeRef val = copyAXAttr(el, attr);
	if (!val) {
		return fallback;
	}
	BOOL result = fallback;
	if (CFGetTypeID(val) == CFBooleanGetTypeID()) {
		result = CFBooleanGetValue((CFBooleanRef)val) ? YES : NO;
	} else if (CFGetTypeID(val) == CFNumberGetTypeID()) {
		int num = 0;
		if (CFNumberGetValue((CFNumberRef)val, kCFNumberIntType, &num)) {
			result = (num != 0);
		}
	}
	CFRelease(val);
	return result;
}

static BOOL isAXAttrSettable(AXUIElementRef el, CFStringRef attr) {
	Boolean settable = false;
	return AXUIElementIsAttributeSettable(el, attr, &settable) == kAXErrorSuccess && settable;
}

static BOOL isElementOrAncestorSelected(AXUIElementRef el) {
	if (readAXBool(el, kAXSelectedAttribute, NO)) {
		return YES;
	}
	AXUIElementRef cur = (AXUIElementRef)CFRetain(el);
	BOOL selected = NO;
	for (int up = 0; up < 3; up++) {
		CFTypeRef parent = copyAXAttr(cur, kAXParentAttribute);
		CFRelease(cur);
		if (!parent || CFGetTypeID(parent) != AXUIElementGetTypeID()) {
			if (parent) CFRelease(parent);
			return NO;
		}
		cur = (AXUIElementRef)parent;
		if (readAXBool(cur, kAXSelectedAttribute, NO)) {
			selected = YES;
			CFRelease(cur);
			return selected;
		}
	}
	CFRelease(cur);
	return NO;
}

static AXUIElementRef copyPrimaryWindow(int pid) {
	AXUIElementRef app = AXUIElementCreateApplication((pid_t)pid);
	if (!app) {
		return NULL;
	}
	CFTypeRef winsRef = copyAXAttr(app, kAXWindowsAttribute);
	CFRelease(app);
	if (!winsRef) {
		return NULL;
	}
	AXUIElementRef chosen = NULL;
	if (CFGetTypeID(winsRef) == CFArrayGetTypeID()) {
		CFArrayRef wins = (CFArrayRef)winsRef;
		CFIndex count = CFArrayGetCount(wins);
		for (CFIndex i = 0; i < count; i++) {
			AXUIElementRef w = (AXUIElementRef)CFArrayGetValueAtIndex(wins, i);
			NSString *subrole = copyAXString(w, kAXSubroleAttribute);
			if ([subrole isEqualToString:@"AXStandardWindow"]) {
				chosen = (AXUIElementRef)CFRetain(w);
				break;
			}
		}
		if (!chosen && count > 0) {
			chosen = (AXUIElementRef)CFRetain((AXUIElementRef)CFArrayGetValueAtIndex(wins, 0));
		}
	}
	CFRelease(winsRef);
	return chosen;
}

static void walkInspect(AXUIElementRef el, int depth, int *visited, NSString *targetConvID, GeminiUIStateC *out) {
	if (!el || depth > kMaxAXDepth || *visited >= kMaxAXNodes) {
		return;
	}
	(*visited)++;

	NSString *ident = copyAXString(el, kAXIdentifierAttribute);
	NSString *role = copyAXString(el, kAXRoleAttribute);

	if (ident.length > 0) {
		if ([ident hasPrefix:@"sidebar.conversation."]) {
			out->sidebar_conv_count++;
			if ([ident isEqualToString:targetConvID]) {
				out->has_conv = 1;
				if (isElementOrAncestorSelected(el)) {
					out->conv_selected = 1;
				}
			}
		} else if ([ident isEqualToString:@"sidebar_toggle"]) {
			out->has_sidebar_toggle = 1;
		} else if ([ident isEqualToString:@"stop_button"]) {
			out->busy = 1;
		} else if ([ident isEqualToString:@"send_button"]) {
			if (readAXBool(el, kAXEnabledAttribute, YES)) {
				out->has_send_enabled = 1;
			}
		}
	}

	if (!out->has_composer && [role isEqualToString:@"AXTextArea"] && isAXAttrSettable(el, kAXValueAttribute)) {
		out->has_composer = 1;
		NSString *val = copyAXString(el, kAXValueAttribute);
		if (val != nil) {
			NSString *trimmed = [val stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
			if (trimmed.length > 0) {
				out->composer_non_empty = 1;
			}
		}
	}

	CFTypeRef childrenRef = copyAXAttr(el, kAXChildrenAttribute);
	if (!childrenRef) {
		return;
	}
	if (CFGetTypeID(childrenRef) == CFArrayGetTypeID()) {
		CFArrayRef children = (CFArrayRef)childrenRef;
		CFIndex count = CFArrayGetCount(children);
		for (CFIndex i = 0; i < count; i++) {
			if (*visited >= kMaxAXNodes) {
				break;
			}
			AXUIElementRef child = (AXUIElementRef)CFArrayGetValueAtIndex(children, i);
			walkInspect(child, depth + 1, visited, targetConvID, out);
		}
	}
	CFRelease(childrenRef);
}

static AXUIElementRef findByIdentifier(AXUIElementRef el, int depth, int *visited, NSString *targetID) {
	if (!el || depth > kMaxAXDepth || *visited >= kMaxAXNodes) {
		return NULL;
	}
	(*visited)++;

	NSString *ident = copyAXString(el, kAXIdentifierAttribute);
	if (ident != nil && [ident isEqualToString:targetID]) {
		return (AXUIElementRef)CFRetain(el);
	}

	CFTypeRef childrenRef = copyAXAttr(el, kAXChildrenAttribute);
	if (!childrenRef) {
		return NULL;
	}
	AXUIElementRef found = NULL;
	if (CFGetTypeID(childrenRef) == CFArrayGetTypeID()) {
		CFArrayRef children = (CFArrayRef)childrenRef;
		CFIndex count = CFArrayGetCount(children);
		for (CFIndex i = 0; i < count; i++) {
			if (*visited >= kMaxAXNodes) {
				break;
			}
			AXUIElementRef child = (AXUIElementRef)CFArrayGetValueAtIndex(children, i);
			found = findByIdentifier(child, depth + 1, visited, targetID);
			if (found) {
				break;
			}
		}
	}
	CFRelease(childrenRef);
	return found;
}

static AXUIElementRef findComposer(AXUIElementRef el, int depth, int *visited) {
	if (!el || depth > kMaxAXDepth || *visited >= kMaxAXNodes) {
		return NULL;
	}
	(*visited)++;

	NSString *role = copyAXString(el, kAXRoleAttribute);
	if ([role isEqualToString:@"AXTextArea"] && isAXAttrSettable(el, kAXValueAttribute)) {
		return (AXUIElementRef)CFRetain(el);
	}

	CFTypeRef childrenRef = copyAXAttr(el, kAXChildrenAttribute);
	if (!childrenRef) {
		return NULL;
	}
	AXUIElementRef found = NULL;
	if (CFGetTypeID(childrenRef) == CFArrayGetTypeID()) {
		CFArrayRef children = (CFArrayRef)childrenRef;
		CFIndex count = CFArrayGetCount(children);
		for (CFIndex i = 0; i < count; i++) {
			if (*visited >= kMaxAXNodes) {
				break;
			}
			AXUIElementRef child = (AXUIElementRef)CFArrayGetValueAtIndex(children, i);
			found = findComposer(child, depth + 1, visited);
			if (found) {
				break;
			}
		}
	}
	CFRelease(childrenRef);
	return found;
}

int geminiAXIsTrusted(void) {
	return AXIsProcessTrusted() ? 1 : 0;
}

int geminiFindPID(const char *bundleID) {
	@autoreleasepool {
		if (!bundleID) {
			return 0;
		}
		NSString *bid = [NSString stringWithUTF8String:bundleID];
		if (!bid) {
			return 0;
		}
		NSArray<NSRunningApplication *> *apps = [NSRunningApplication runningApplicationsWithBundleIdentifier:bid];
		if (apps.count == 0) {
			return 0;
		}
		return (int)apps.firstObject.processIdentifier;
	}
}

int geminiWindowCount(int pid) {
	@autoreleasepool {
		AXUIElementRef app = AXUIElementCreateApplication((pid_t)pid);
		if (!app) {
			return 0;
		}
		CFTypeRef winsRef = copyAXAttr(app, kAXWindowsAttribute);
		CFRelease(app);
		if (!winsRef) {
			return 0;
		}
		int count = 0;
		if (CFGetTypeID(winsRef) == CFArrayGetTypeID()) {
			count = (int)CFArrayGetCount((CFArrayRef)winsRef);
		}
		CFRelease(winsRef);
		return count;
	}
}

int geminiInspectWindow(int pid, const char *sessionID, GeminiUIStateC *out) {
	@autoreleasepool {
		if (!out || !sessionID) {
			return -1;
		}
		memset(out, 0, sizeof(*out));
		AXUIElementRef win = copyPrimaryWindow(pid);
		if (!win) {
			return -2;
		}
		NSString *session = [NSString stringWithUTF8String:sessionID];
		NSString *targetConvID = [@"sidebar.conversation." stringByAppendingString:(session ?: @"")];
		int visited = 0;
		walkInspect(win, 0, &visited, targetConvID, out);
		CFRelease(win);
		return 0;
	}
}

int geminiPressIdentifier(int pid, const char *identifier) {
	@autoreleasepool {
		if (!identifier) {
			return -1;
		}
		AXUIElementRef win = copyPrimaryWindow(pid);
		if (!win) {
			return -2;
		}
		NSString *targetID = [NSString stringWithUTF8String:identifier];
		int visited = 0;
		AXUIElementRef el = findByIdentifier(win, 0, &visited, targetID);
		CFRelease(win);
		if (!el) {
			return -3;
		}
		// SwiftUI AXPress buttons can return kAXErrorAttributeUnsupported (-25205)
		// even when the press succeeds; callers verify the resulting UI state.
		AXUIElementPerformAction(el, kAXPressAction);
		CFRelease(el);
		return 0;
	}
}

int geminiSetComposer(int pid, const char *utf8Bytes, size_t byteLen) {
	@autoreleasepool {
		AXUIElementRef win = copyPrimaryWindow(pid);
		if (!win) {
			return -1;
		}
		int visited = 0;
		AXUIElementRef composer = findComposer(win, 0, &visited);
		CFRelease(win);
		if (!composer) {
			return -2;
		}
		NSString *text = @"";
		if (utf8Bytes != NULL && byteLen > 0) {
			text = [[NSString alloc] initWithBytes:utf8Bytes length:byteLen encoding:NSUTF8StringEncoding];
			if (!text) {
				CFRelease(composer);
				return -3;
			}
		}
		AXError err = AXUIElementSetAttributeValue(composer, kAXValueAttribute, (__bridge CFTypeRef)text);
		if (err != kAXErrorSuccess) {
			CFRelease(composer);
			return -4;
		}
		NSString *readBack = copyAXString(composer, kAXValueAttribute);
		CFRelease(composer);
		if (!readBack || ![readBack isEqualToString:text]) {
			return -5;
		}
		return 0;
	}
}

int geminiComposerEmpty(int pid) {
	@autoreleasepool {
		AXUIElementRef win = copyPrimaryWindow(pid);
		if (!win) {
			return -1;
		}
		int visited = 0;
		AXUIElementRef composer = findComposer(win, 0, &visited);
		CFRelease(win);
		if (!composer) {
			return -2;
		}
		NSString *val = copyAXString(composer, kAXValueAttribute);
		CFRelease(composer);
		if (!val) {
			return 1;
		}
		NSString *trimmed = [val stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
		return trimmed.length == 0 ? 1 : 0;
	}
}
