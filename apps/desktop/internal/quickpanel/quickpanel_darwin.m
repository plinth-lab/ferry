//go:build darwin

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <Carbon/Carbon.h>
#import <ApplicationServices/ApplicationServices.h>
#import <dispatch/dispatch.h>
#import <string.h>
#import <stdint.h>
#import "quickpanel_darwin.h"

extern void ferryQuickOnClipCaptured(const char *jsonStr);
extern void ferryQuickIgnoreTextHash(const char *textStr);
extern void ferryQuickBumpItem(const char *itemIDStr);
extern void ferryQuickRefreshExpandRules(void);

@interface FerryQuickPanel : NSPanel
@end

@implementation FerryQuickPanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }
@end

@interface FerryQuickController : NSObject <WKScriptMessageHandler, WKNavigationDelegate, NSWindowDelegate>
- (void)pollPasteboard:(NSTimer *)timer;
- (void)handleExternalSpaceOrAppChange:(NSNotification *)note;
@end

static FerryQuickPanel *gPanel = nil;
static WKWebView *gWebView = nil;
static FerryQuickController *gController = nil;
static NSString *gPanelURL = nil;
static NSRunningApplication *gPrevApp = nil;
static id gGlobalMouseMonitor = nil;
static id gLocalMouseMonitor = nil;
static NSTimer *gClipTimer = nil;
static NSInteger gLastChangeCount = -1;
static NSInteger gIgnoredChangeCount = -1;
static CFTimeInterval gShownAt = 0;
static CFTimeInterval gLastToggleAt = 0;
static uint64_t gRevealSeq = 0;
static NSMutableSet<NSString *> *gSentIconBundles = nil;
static EventHotKeyRef gHotKeyRef = NULL;
static char gHotkeyLabel[32] = "⇧⌘V";

// Lightweight CGEventTap global text expansion state (main-thread owned, zero-lock)
static CFMachPortRef gExpandTap = NULL;
static CFRunLoopSourceRef gExpandRunLoopSource = NULL;
static NSArray<NSDictionary *> *gExpandRules = nil;
static NSMutableString *gExpandBuf = nil;
static CFTimeInterval gExpandLastKeyAt = 0;
static BOOL gExpandingNow = NO;
static BOOL gSuppressClipObserver = NO;
static const int64_t kFerrySyntheticTag = 0x464552524558504ELL;

static void ferryEnsureExpandTapOnMain(void);
static void ferryStopExpandTapOnMain(void);

static void ferryQuickEvalToast(NSString *msg) {
    if (gWebView == nil || msg == nil) return;
    NSString *escaped = [msg stringByReplacingOccurrencesOfString:@"\\" withString:@"\\\\"];
    escaped = [escaped stringByReplacingOccurrencesOfString:@"'" withString:@"\\'"];
    NSString *js = [NSString stringWithFormat:@"window.__ferryQuickToast && window.__ferryQuickToast('%@')", escaped];
    [gWebView evaluateJavaScript:js completionHandler:nil];
}

static void ferryQuickSyncMetaJS(void) {
    BOOL trusted = AXIsProcessTrusted();
    if (trusted && (gExpandTap == NULL || !CFMachPortIsValid(gExpandTap) || !CGEventTapIsEnabled(gExpandTap))) {
        ferryEnsureExpandTapOnMain();
    }
    BOOL expandActive = (trusted && gExpandTap != NULL && CFMachPortIsValid(gExpandTap) && CGEventTapIsEnabled(gExpandTap));
    NSUInteger ruleCount = (gExpandRules != nil) ? gExpandRules.count : 0;
    if (gWebView == nil) return;
    NSString *js = [NSString stringWithFormat:
        @"window.__ferryQuickSetMeta && window.__ferryQuickSetMeta(%s, '%s', %s, %lu)",
        trusted ? "true" : "false",
        gHotkeyLabel,
        expandActive ? "true" : "false",
        (unsigned long)ruleCount];
    [gWebView evaluateJavaScript:js completionHandler:nil];
}

static void ferryQuickStopMouseMonitor(void) {
    if (gGlobalMouseMonitor != nil) {
        [NSEvent removeMonitor:gGlobalMouseMonitor];
        gGlobalMouseMonitor = nil;
    }
    if (gLocalMouseMonitor != nil) {
        [NSEvent removeMonitor:gLocalMouseMonitor];
        gLocalMouseMonitor = nil;
    }
}

static void ferryQuickHideOnMain(void) {
    gRevealSeq++;
    ferryQuickStopMouseMonitor();
    if (gPanel != nil && [gPanel isVisible]) {
        [gPanel resignKeyWindow];
        [gPanel orderOut:nil];
        [gPanel setAlphaValue:1.0];
        if (gWebView != nil) {
            [gWebView evaluateJavaScript:@"window.__ferryQuickOnHide && window.__ferryQuickOnHide()" completionHandler:nil];
        }
    }
}

static void ferryQuickRevealNow(uint64_t seq) {
    if (gPanel == nil || ![gPanel isVisible]) return;
    if (seq != 0 && seq != gRevealSeq) return;
    if ([gPanel alphaValue] < 0.99) {
        [gPanel setAlphaValue:1.0];
    }
}

static void ferryQuickEnsurePanel(void) {
    if (gPanel != nil) return;

    NSScreen *scr = [NSScreen mainScreen];
    NSRect sf = scr ? scr.frame : NSMakeRect(0, 0, 1440, 900);
    NSRect frame = NSMakeRect(sf.origin.x, sf.origin.y, sf.size.width, 342);

    gPanel = [[FerryQuickPanel alloc]
        initWithContentRect:frame
                  styleMask:(NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel)
                    backing:NSBackingStoreBuffered
                      defer:NO];
    [gPanel setLevel:NSPopUpMenuWindowLevel];
    [gPanel setFloatingPanel:YES];
    [gPanel setWorksWhenModal:YES];
    [gPanel setBecomesKeyOnlyIfNeeded:NO];
    [gPanel setCollectionBehavior:(NSWindowCollectionBehaviorCanJoinAllSpaces |
                                   NSWindowCollectionBehaviorFullScreenAuxiliary |
                                   NSWindowCollectionBehaviorStationary |
                                   NSWindowCollectionBehaviorIgnoresCycle)];
    // Solid opaque panel + opaque WKWebView: ZERO behind-window vibrancy flicker & maximum 120fps WebKit compositing!
    [gPanel setOpaque:YES];
    [gPanel setBackgroundColor:[NSColor windowBackgroundColor]];
    [gPanel setHasShadow:YES];
    [gPanel setHidesOnDeactivate:NO];
    [gPanel setMovable:NO];
    [gPanel setReleasedWhenClosed:NO];
    [gPanel setDelegate:gController];

    WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
    WKUserContentController *ucc = [[WKUserContentController alloc] init];
    [ucc addScriptMessageHandler:gController name:@"ferryQuick"];
    cfg.userContentController = ucc;
    [ucc release];

    gWebView = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, frame.size.width, frame.size.height) configuration:cfg];
    [cfg release];
    [gWebView setAutoresizingMask:(NSViewWidthSizable | NSViewHeightSizable)];
    [gWebView setValue:@YES forKey:@"drawsBackground"];
    gWebView.navigationDelegate = gController;

    [gPanel setContentView:gWebView];

    if (gPanelURL != nil) {
        NSURL *u = [NSURL URLWithString:gPanelURL];
        if (u != nil) {
            [gWebView loadRequest:[NSURLRequest requestWithURL:u]];
        }
    }
}

static NSScreen *ferryScreenForMouse(void) {
    NSPoint mouse = [NSEvent mouseLocation];
    for (NSScreen *s in [NSScreen screens]) {
        if (NSPointInRect(mouse, s.frame)) {
            return s;
        }
    }
    return [NSScreen mainScreen];
}

static void ferryQuickShowOnMain(void) {
    ferryQuickEnsurePanel();
    if (gPanel == nil) return;

    NSRunningApplication *front = [[NSWorkspace sharedWorkspace] frontmostApplication];
    NSRunningApplication *selfApp = [NSRunningApplication currentApplication];
    if (front != nil && front.processIdentifier != selfApp.processIdentifier) {
        if (gPrevApp != nil) [gPrevApp release];
        gPrevApp = [front retain];
    }

    NSScreen *scr = ferryScreenForMouse();
    if (scr != nil) {
        NSRect sf = scr.frame;
        NSRect targetFrame = NSMakeRect(sf.origin.x, sf.origin.y, sf.size.width, 342);
        if (!NSEqualRects(gPanel.frame, targetFrame)) {
            [gPanel setFrame:targetFrame display:YES];
        }
    }

    // Zero-flash reveal: order front at alpha=0 so WebKit wakes up and paints the fresh list
    // BEFORE becoming visible; Vue posts readyToReveal right after rAF (with 65ms hard fallback).
    if (gExpandBuf != nil) [gExpandBuf setString:@""];
    uint64_t seq = ++gRevealSeq;
    [gPanel setLevel:NSPopUpMenuWindowLevel];
    [gPanel setAlphaValue:0.0];
    [gPanel orderFrontRegardless];
    [gPanel makeKeyWindow];
    gShownAt = CFAbsoluteTimeGetCurrent();

    if (gWebView != nil) {
        [gPanel makeFirstResponder:gWebView];
        ferryQuickSyncMetaJS();
        NSString *js = [NSString stringWithFormat:@"window.__ferryQuickOnShow ? window.__ferryQuickOnShow(%llu) : null", seq];
        [gWebView evaluateJavaScript:js completionHandler:nil];
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(65 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
            ferryQuickRevealNow(seq);
        });
    } else {
        [gPanel setAlphaValue:1.0];
    }

    ferryQuickStopMouseMonitor();
    NSEventMask clickMask = (NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown | NSEventMaskOtherMouseDown);
    gGlobalMouseMonitor = [NSEvent addGlobalMonitorForEventsMatchingMask:clickMask
                                                                 handler:^(NSEvent *event) {
        if (gPanel == nil || ![gPanel isVisible]) return;
        if ((CFAbsoluteTimeGetCurrent() - gShownAt) < 0.22) return;
        NSPoint loc = [NSEvent mouseLocation];
        NSRect hitRect = NSInsetRect(gPanel.frame, -2, -2);
        if (!NSPointInRect(loc, hitRect)) {
            ferryQuickHideOnMain();
        }
    }];
    gLocalMouseMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:clickMask
                                                               handler:^NSEvent *(NSEvent *event) {
        if (gPanel != nil && [gPanel isVisible] && (CFAbsoluteTimeGetCurrent() - gShownAt) >= 0.22) {
            if (event.window != gPanel) {
                ferryQuickHideOnMain();
            }
        }
        return event;
    }];
}

static void ferryQuickToggleOnMain(void) {
    CFTimeInterval now = CFAbsoluteTimeGetCurrent();
    if ((now - gLastToggleAt) < 0.18) return;
    gLastToggleAt = now;
    if (gPanel != nil && [gPanel isVisible]) {
        ferryQuickHideOnMain();
    } else {
        ferryQuickShowOnMain();
    }
}

static OSStatus ferryHotKeyHandler(EventHandlerCallRef nextHandler, EventRef theEvent, void *userData) {
    dispatch_async(dispatch_get_main_queue(), ^{
        ferryQuickToggleOnMain();
    });
    return noErr;
}

static void ferryRegisterGlobalHotkey(void) {
    EventTypeSpec spec;
    spec.eventClass = kEventClassKeyboard;
    spec.eventKind = kEventHotKeyPressed;
    InstallApplicationEventHandler(&ferryHotKeyHandler, 1, &spec, NULL, NULL);

    EventHotKeyID hkID;
    hkID.signature = 'FRYQ';
    hkID.id = 1;

    OSStatus st = RegisterEventHotKey(9, cmdKey | shiftKey, hkID, GetApplicationEventTarget(), 0, &gHotKeyRef);
    if (st == noErr) {
        snprintf(gHotkeyLabel, sizeof(gHotkeyLabel), "⇧⌘V");
        return;
    }
    st = RegisterEventHotKey(9, cmdKey | optionKey, hkID, GetApplicationEventTarget(), 0, &gHotKeyRef);
    if (st == noErr) {
        snprintf(gHotkeyLabel, sizeof(gHotkeyLabel), "⌥⌘V");
        return;
    }
    st = RegisterEventHotKey(9, controlKey | shiftKey, hkID, GetApplicationEventTarget(), 0, &gHotKeyRef);
    if (st == noErr) {
        snprintf(gHotkeyLabel, sizeof(gHotkeyLabel), "⌃⇧V");
    }
}

// Writes pre-prepared PNG (+ optional TIFF generated off-main-thread) to NSPasteboard on main thread (0ms freeze!)
static void ferryWritePreparedImageToPasteboard(NSData *pngData, NSData *tiffData) {
    if (pngData == nil || pngData.length == 0) return;
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    [pb clearContents];
    if (tiffData != nil && tiffData.length > 0) {
        [pb declareTypes:@[NSPasteboardTypePNG, NSPasteboardTypeTIFF] owner:nil];
        [pb setData:pngData forType:NSPasteboardTypePNG];
        [pb setData:tiffData forType:NSPasteboardTypeTIFF];
    } else {
        [pb declareTypes:@[NSPasteboardTypePNG] owner:nil];
        [pb setData:pngData forType:NSPasteboardTypePNG];
    }
    gIgnoredChangeCount = pb.changeCount;
    gLastChangeCount = pb.changeCount;
}

static void ferryPostTaggedKey(CGEventSourceRef src, CGKeyCode keyCode, CGEventFlags flags, BOOL keyDown) {
    CGEventRef ev = CGEventCreateKeyboardEvent(src, keyCode, keyDown);
    if (ev == NULL) return;
    CGEventSetIntegerValueField(ev, kCGEventSourceUserData, kFerrySyntheticTag);
    if (flags != 0) {
        CGEventSetFlags(ev, flags);
    }
    CGEventPost(kCGSessionEventTap, ev);
    CFRelease(ev);
}

static void ferrySendSyntheticCmdV(void) {
    CGEventSourceRef src = CGEventSourceCreate(kCGEventSourceStatePrivate);
    ferryPostTaggedKey(src, (CGKeyCode)kVK_ANSI_V, kCGEventFlagMaskCommand, YES);
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(18 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
        ferryPostTaggedKey(src, (CGKeyCode)kVK_ANSI_V, kCGEventFlagMaskCommand, NO);
        if (src != NULL) CFRelease(src);
    });
}

static NSUInteger ferryComposedCharCount(NSString *str) {
    if (str == nil || str.length == 0) return 0;
    __block NSUInteger count = 0;
    [str enumerateSubstringsInRange:NSMakeRange(0, str.length)
                            options:(NSStringEnumerationByComposedCharacterSequences | NSStringEnumerationSubstringNotRequired)
                         usingBlock:^(NSString *sub, NSRange r, NSRange er, BOOL *stop) {
        count++;
    }];
    return count;
}

static void ferryPopLastComposedChar(NSMutableString *buf) {
    if (buf == nil || buf.length == 0) return;
    NSRange lastRange = [buf rangeOfComposedCharacterSequenceAtIndex:(buf.length - 1)];
    if (lastRange.location != NSNotFound && lastRange.length > 0) {
        [buf deleteCharactersInRange:lastRange];
    }
}

static NSString *ferryExpandTemplateVariables(NSString *tpl, NSString *clipText) {
    if (tpl == nil) return @"";
    NSMutableString *out = [tpl mutableCopy];
    if ([out rangeOfString:@"{{date}}"].location != NSNotFound) {
        NSDateFormatter *df = [[NSDateFormatter alloc] init];
        [df setLocale:[NSLocale localeWithLocaleIdentifier:@"en_US_POSIX"]];
        [df setDateFormat:@"yyyy-MM-dd"];
        NSString *dateStr = [df stringFromDate:[NSDate date]] ?: @"";
        [df release];
        [out replaceOccurrencesOfString:@"{{date}}" withString:dateStr options:0 range:NSMakeRange(0, out.length)];
    }
    if ([out rangeOfString:@"{{time}}"].location != NSNotFound) {
        NSDateFormatter *tf = [[NSDateFormatter alloc] init];
        [tf setLocale:[NSLocale localeWithLocaleIdentifier:@"en_US_POSIX"]];
        [tf setDateFormat:@"HH:mm"];
        NSString *timeStr = [tf stringFromDate:[NSDate date]] ?: @"";
        [tf release];
        [out replaceOccurrencesOfString:@"{{time}}" withString:timeStr options:0 range:NSMakeRange(0, out.length)];
    }
    if ([out rangeOfString:@"{{clipboard}}"].location != NSNotFound) {
        NSString *clip = clipText ?: @"";
        [out replaceOccurrencesOfString:@"{{clipboard}}" withString:clip options:0 range:NSMakeRange(0, out.length)];
    }
    return [out autorelease];
}

static void ferryPerformTextExpansionOnMain(NSString *templateText, NSUInteger backspaceCount) {
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    NSString *origText = [[pb stringForType:NSPasteboardTypeString] copy];

    // Snapshot full pasteboard items & types so images/RTF/plain text are faithfully restored
    NSMutableArray<NSDictionary<NSString *, NSData *> *> *savedItems = [[NSMutableArray alloc] init];
    for (NSPasteboardItem *item in pb.pasteboardItems) {
        NSMutableDictionary<NSString *, NSData *> *typeMap = [NSMutableDictionary dictionary];
        for (NSPasteboardType t in item.types) {
            NSData *d = [item dataForType:t];
            if (d != nil) {
                typeMap[t] = d;
            }
        }
        if (typeMap.count > 0) {
            [savedItems addObject:typeMap];
        }
    }

    NSString *expanded = [ferryExpandTemplateVariables(templateText, origText) copy];
    if (origText != nil) [origText release];

    gSuppressClipObserver = YES;

    // 1. Delete the already-typed prefix characters of the trigger keyword (final char was suppressed)
    if (backspaceCount > 0) {
        CGEventSourceRef bsSrc = CGEventSourceCreate(kCGEventSourceStatePrivate);
        for (NSUInteger i = 0; i < backspaceCount; i++) {
            ferryPostTaggedKey(bsSrc, (CGKeyCode)kVK_Delete, 0, YES);
            ferryPostTaggedKey(bsSrc, (CGKeyCode)kVK_Delete, 0, NO);
        }
        if (bsSrc != NULL) CFRelease(bsSrc);
    }

    if (expanded.length == 0) {
        [savedItems release];
        [expanded release];
        gSuppressClipObserver = NO;
        gExpandingNow = NO;
        return;
    }

    // 2. Write expanded text to pasteboard without polluting QuickPanel history
    [pb clearContents];
    [pb setString:expanded forType:NSPasteboardTypeString];
    NSInteger writtenCC = pb.changeCount;
    gIgnoredChangeCount = writtenCC;
    gLastChangeCount = writtenCC;

    NSString *ignoreCopy = [expanded copy];
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        ferryQuickIgnoreTextHash([ignoreCopy UTF8String]);
        [ignoreCopy release];
    });

    // 3. Send tagged synthetic Cmd+V after brief settle so backspaces commit first
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(24 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
        ferrySendSyntheticCmdV();
    });

    // 4. Restore original pasteboard once target app has read Cmd+V (only if untouched by user)
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(220 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
        NSPasteboard *pb2 = [NSPasteboard generalPasteboard];
        if (pb2.changeCount == writtenCC) {
            [pb2 clearContents];
            if (savedItems.count > 0) {
                NSMutableArray<NSPasteboardItem *> *restoreObjs = [NSMutableArray arrayWithCapacity:savedItems.count];
                for (NSDictionary<NSString *, NSData *> *tmap in savedItems) {
                    NSPasteboardItem *pi = [[NSPasteboardItem alloc] init];
                    for (NSString *t in tmap) {
                        [pi setData:tmap[t] forType:t];
                    }
                    [restoreObjs addObject:pi];
                    [pi release];
                }
                [pb2 writeObjects:restoreObjs];
            }
            gIgnoredChangeCount = pb2.changeCount;
            gLastChangeCount = pb2.changeCount;
        }
        [savedItems release];
        [expanded release];
        gSuppressClipObserver = NO;
        gExpandingNow = NO;
    });
}

static CGEventRef ferryExpandEventCallback(CGEventTapProxy proxy, CGEventType type, CGEventRef event, void *refcon) {
    if (type == kCGEventTapDisabledByTimeout || type == kCGEventTapDisabledByUserInput) {
        if (gExpandTap != NULL) {
            CGEventTapEnable(gExpandTap, true);
        }
        return event;
    }

    if (gExpandingNow) {
        return event;
    }
    if (CGEventGetIntegerValueField(event, kCGEventSourceUserData) == kFerrySyntheticTag) {
        return event;
    }

    if (type == kCGEventLeftMouseDown || type == kCGEventRightMouseDown) {
        if (gExpandBuf != nil && gExpandBuf.length > 0) {
            [gExpandBuf setString:@""];
        }
        return event;
    }

    if (type != kCGEventKeyDown) {
        return event;
    }
    if (gExpandRules == nil || gExpandRules.count == 0) {
        return event;
    }

    // Security guard: NEVER inspect or expand inside macOS Secure Event Input (password fields!)
    if (IsSecureEventInputEnabled()) {
        if (gExpandBuf != nil && gExpandBuf.length > 0) [gExpandBuf setString:@""];
        return event;
    }

    // Self-trigger guard: never expand while typing inside Ferry.app / QuickPanel itself
    if ((gPanel != nil && [gPanel isVisible]) || [[NSApplication sharedApplication] isActive]) {
        if (gExpandBuf != nil && gExpandBuf.length > 0) [gExpandBuf setString:@""];
        return event;
    }

    // Ignore shortcuts with Cmd / Ctrl / Option modifiers (allow Shift / CapsLock)
    CGEventFlags flags = CGEventGetFlags(event);
    if (flags & (kCGEventFlagMaskCommand | kCGEventFlagMaskControl | kCGEventFlagMaskAlternate)) {
        if (gExpandBuf != nil && gExpandBuf.length > 0) [gExpandBuf setString:@""];
        return event;
    }

    if (gExpandBuf == nil) {
        gExpandBuf = [[NSMutableString alloc] initWithCapacity:64];
    }

    CFTimeInterval now = CFAbsoluteTimeGetCurrent();
    if (gExpandLastKeyAt > 0 && (now - gExpandLastKeyAt) > 4.0) {
        [gExpandBuf setString:@""];
    }
    gExpandLastKeyAt = now;

    CGKeyCode kc = (CGKeyCode)CGEventGetIntegerValueField(event, kCGKeyboardEventKeycode);
    if (kc == kVK_Delete) {
        ferryPopLastComposedChar(gExpandBuf);
        return event;
    }
    switch (kc) {
        case kVK_Return:
        case kVK_ANSI_KeypadEnter:
        case kVK_Tab:
        case kVK_Escape:
        case kVK_ForwardDelete:
        case kVK_LeftArrow:
        case kVK_RightArrow:
        case kVK_DownArrow:
        case kVK_UpArrow:
        case kVK_Home:
        case kVK_End:
        case kVK_PageUp:
        case kVK_PageDown:
            if (gExpandBuf.length > 0) [gExpandBuf setString:@""];
            return event;
        default:
            break;
    }

    UniChar chars[8];
    UniCharCount actualLen = 0;
    CGEventKeyboardGetUnicodeString(event, 8, &actualLen, chars);
    if (actualLen == 0) {
        return event;
    }
    if (actualLen == 1 && chars[0] < 0x20) {
        if (gExpandBuf.length > 0) [gExpandBuf setString:@""];
        return event;
    }

    NSString *typed = [[NSString alloc] initWithCharacters:chars length:(NSUInteger)actualLen];
    [gExpandBuf appendString:typed];
    if (gExpandBuf.length > 64) {
        [gExpandBuf deleteCharactersInRange:NSMakeRange(0, gExpandBuf.length - 64)];
    }

    for (NSDictionary *rule in gExpandRules) {
        NSString *kw = rule[@"keyword"];
        NSString *tpl = rule[@"text"];
        if (kw.length >= 2 && tpl.length > 0 && [gExpandBuf hasSuffix:kw]) {
            NSUInteger kwChars = ferryComposedCharCount(kw);
            NSUInteger typedChars = ferryComposedCharCount(typed);
            NSUInteger bsCount = (kwChars > typedChars) ? (kwChars - typedChars) : 0;
            [gExpandBuf setString:@""];
            gExpandingNow = YES;
            NSString *tplCopy = [tpl copy];
            [typed release];
            dispatch_async(dispatch_get_main_queue(), ^{
                ferryPerformTextExpansionOnMain(tplCopy, bsCount);
                [tplCopy release];
            });
            return NULL; // Suppress final trigger keystroke cleanly (zero flicker!)
        }
    }

    [typed release];
    return event;
}

static void ferryEnsureExpandTapOnMain(void) {
    if (!AXIsProcessTrusted()) {
        return;
    }
    if (gExpandTap != NULL) {
        if (CFMachPortIsValid(gExpandTap)) {
            CGEventTapEnable(gExpandTap, true);
            if (CGEventTapIsEnabled(gExpandTap)) {
                return;
            }
        }
        // Stale or invalidated Mach port (e.g. after TCC toggle/sleep): rebuild tap while keeping gExpandRules
        CGEventTapEnable(gExpandTap, false);
        if (gExpandRunLoopSource != NULL) {
            CFRunLoopRemoveSource(CFRunLoopGetMain(), gExpandRunLoopSource, kCFRunLoopCommonModes);
            CFRelease(gExpandRunLoopSource);
            gExpandRunLoopSource = NULL;
        }
        CFMachPortInvalidate(gExpandTap);
        CFRelease(gExpandTap);
        gExpandTap = NULL;
    }
    if (gExpandBuf == nil) {
        gExpandBuf = [[NSMutableString alloc] initWithCapacity:64];
    }
    CGEventMask mask = CGEventMaskBit(kCGEventKeyDown) |
                       CGEventMaskBit(kCGEventLeftMouseDown) |
                       CGEventMaskBit(kCGEventRightMouseDown);
    gExpandTap = CGEventTapCreate(
        kCGSessionEventTap,
        kCGHeadInsertEventTap,
        kCGEventTapOptionDefault,
        mask,
        ferryExpandEventCallback,
        NULL
    );
    if (gExpandTap == NULL) {
        return;
    }
    gExpandRunLoopSource = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, gExpandTap, 0);
    if (gExpandRunLoopSource == NULL) {
        CFMachPortInvalidate(gExpandTap);
        CFRelease(gExpandTap);
        gExpandTap = NULL;
        return;
    }
    CFRunLoopAddSource(CFRunLoopGetMain(), gExpandRunLoopSource, kCFRunLoopCommonModes);
    CGEventTapEnable(gExpandTap, true);
}

static void ferryStopExpandTapOnMain(void) {
    if (gExpandTap != NULL) {
        CGEventTapEnable(gExpandTap, false);
        if (gExpandRunLoopSource != NULL) {
            CFRunLoopRemoveSource(CFRunLoopGetMain(), gExpandRunLoopSource, kCFRunLoopCommonModes);
            CFRelease(gExpandRunLoopSource);
            gExpandRunLoopSource = NULL;
        }
        CFMachPortInvalidate(gExpandTap);
        CFRelease(gExpandTap);
        gExpandTap = NULL;
    }
    if (gExpandBuf != nil) {
        [gExpandBuf release];
        gExpandBuf = nil;
    }
    if (gExpandRules != nil) {
        [gExpandRules release];
        gExpandRules = nil;
    }
}

// Fast 0.001ms PNG IHDR width/height reader (avoids decoding 3K Retina bitmaps on capture!)
static BOOL ferryReadPNGDimensions(NSData *png, NSInteger *outW, NSInteger *outH) {
    if (png == nil || png.length < 24) return NO;
    const uint8_t *b = (const uint8_t *)png.bytes;
    static const uint8_t sig[8] = {0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A};
    if (memcmp(b, sig, 8) != 0) return NO;
    if (memcmp(b + 12, "IHDR", 4) != 0) return NO;
    uint32_t w = ((uint32_t)b[16] << 24) | ((uint32_t)b[17] << 16) | ((uint32_t)b[18] << 8) | (uint32_t)b[19];
    uint32_t h = ((uint32_t)b[20] << 24) | ((uint32_t)b[21] << 16) | ((uint32_t)b[22] << 8) | (uint32_t)b[23];
    if (w == 0 || h == 0 || w > 32768 || h > 32768) return NO;
    if (outW) *outW = (NSInteger)w;
    if (outH) *outH = (NSInteger)h;
    return YES;
}

static void ferryWriteAndOptionallyPaste(NSDictionary *msg, BOOL doPaste) {
    NSString *kind = [msg objectForKey:@"kind"];
    NSString *text = [msg objectForKey:@"text"];
    NSString *imageUrl = [msg objectForKey:@"imageUrl"];
    NSString *filePath = [msg objectForKey:@"filePath"];
    NSString *itemId = [msg objectForKey:@"itemId"];
    BOOL shouldBump = [[msg objectForKey:@"bump"] boolValue];

    void (^bumpIfNeeded)(void) = ^{
        if (shouldBump && [itemId isKindOfClass:[NSString class]] && itemId.length > 0) {
            NSString *idCopy = [itemId copy];
            dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
                ferryQuickBumpItem([idCopy UTF8String]);
                [idCopy release];
            });
        }
    };

    void (^finishAction)(BOOL wroteOK) = ^(BOOL wroteOK) {
        if (!wroteOK) {
            ferryQuickEvalToast(@"复制失败：内容不可用");
            return;
        }
        bumpIfNeeded();

        // Always close the QuickPanel immediately once copy or paste succeeds!
        ferryQuickHideOnMain();

        if (!doPaste) {
            return;
        }

        BOOL trusted = AXIsProcessTrusted();
        ferryQuickSyncMetaJS();
        if (!trusted) {
            return;
        }

        if (gPrevApp != nil && !gPrevApp.terminated && ![gPrevApp isActive]) {
            if (@available(macOS 14.0, *)) {
                [[NSApplication sharedApplication] yieldActivationToApplication:gPrevApp];
                [gPrevApp activateWithOptions:NSApplicationActivateAllWindows];
            } else {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
                [gPrevApp activateWithOptions:(NSApplicationActivateAllWindows | NSApplicationActivateIgnoringOtherApps)];
#pragma clang diagnostic pop
            }
        }

        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(135 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
            if (!AXIsProcessTrusted()) return;
            ferrySendSyntheticCmdV();
        });
    };

    if ([kind isEqualToString:@"image"] && [imageUrl isKindOfClass:[NSString class]] && imageUrl.length > 0) {
        NSURL *baseU = (gPanelURL != nil) ? [NSURL URLWithString:gPanelURL] : nil;
        NSURL *u = (baseU != nil) ? [[NSURL URLWithString:imageUrl relativeToURL:baseU] absoluteURL] : [NSURL URLWithString:imageUrl];
        if (u != nil && u.scheme != nil) {
            NSURL *reqURL = [u retain];
            // Hide panel immediately for snappy feel while background thread fetches PNG + builds TIFF!
            ferryQuickHideOnMain();
            dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
                @autoreleasepool {
                    NSData *pngData = [NSData dataWithContentsOfURL:reqURL];
                    [reqURL release];
                    NSData *tiffData = nil;
                    if (pngData != nil && pngData.length > 0) {
                        NSImage *img = [[NSImage alloc] initWithData:pngData];
                        if (img != nil) {
                            tiffData = [[img TIFFRepresentation] retain];
                            [img release];
                        }
                        [pngData retain];
                    }
                    dispatch_async(dispatch_get_main_queue(), ^{
                        if (pngData != nil && pngData.length > 0) {
                            ferryWritePreparedImageToPasteboard(pngData, tiffData);
                            [pngData release];
                            if (tiffData != nil) [tiffData release];
                            finishAction(YES);
                        } else {
                            if (tiffData != nil) [tiffData release];
                            finishAction(NO);
                        }
                    });
                }
            });
            return;
        }
        finishAction(NO);
        return;
    }

    if ([kind isEqualToString:@"file"] && [filePath isKindOfClass:[NSString class]] && filePath.length > 0) {
        NSURL *fu = [NSURL fileURLWithPath:filePath];
        if (fu != nil) {
            NSPasteboard *pb = [NSPasteboard generalPasteboard];
            [pb clearContents];
            [pb writeObjects:@[fu]];
            gIgnoredChangeCount = pb.changeCount;
            gLastChangeCount = pb.changeCount;
            finishAction(YES);
            return;
        }
        finishAction(NO);
        return;
    }

    if ([text isKindOfClass:[NSString class]] && text.length > 0) {
        NSPasteboard *pb = [NSPasteboard generalPasteboard];
        [pb clearContents];
        [pb setString:text forType:NSPasteboardTypeString];
        gIgnoredChangeCount = pb.changeCount;
        gLastChangeCount = pb.changeCount;

        NSString *txtCopy = [text copy];
        dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
            ferryQuickIgnoreTextHash([txtCopy UTF8String]);
            [txtCopy release];
        });
        finishAction(YES);
        return;
    }
    finishAction(NO);
}

static NSString *ferryEncodeAppIconPNG(NSRunningApplication *app) {
    if (app == nil || app.icon == nil) return nil;
    NSSize sz = NSMakeSize(48, 48);
    NSBitmapImageRep *rep = [[NSBitmapImageRep alloc]
        initWithBitmapDataPlanes:NULL
                      pixelsWide:(NSInteger)sz.width
                      pixelsHigh:(NSInteger)sz.height
                   bitsPerSample:8
                 samplesPerPixel:4
                        hasAlpha:YES
                        isPlanar:NO
                  colorSpaceName:NSCalibratedRGBColorSpace
                     bytesPerRow:0
                    bitsPerPixel:0];
    if (rep == nil) return nil;
    [NSGraphicsContext saveGraphicsState];
    NSGraphicsContext *ctx = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
    [NSGraphicsContext setCurrentContext:ctx];
    [app.icon drawInRect:NSMakeRect(0, 0, sz.width, sz.height) fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1.0];
    [NSGraphicsContext restoreGraphicsState];
    NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
    [rep release];
    if (png == nil || png.length == 0) return nil;
    return [png base64EncodedStringWithOptions:0];
}


@implementation FerryQuickController
- (void)userContentController:(WKUserContentController *)userContentController didReceiveScriptMessage:(WKScriptMessage *)message {
    if (![message.body isKindOfClass:[NSDictionary class]]) return;
    NSDictionary *dict = (NSDictionary *)message.body;
    NSString *action = [dict objectForKey:@"action"];
    if ([action isEqualToString:@"hide"]) {
        ferryQuickHideOnMain();
    } else if ([action isEqualToString:@"readyToReveal"]) {
        uint64_t seq = [[dict objectForKey:@"seq"] unsignedLongLongValue];
        ferryQuickRevealNow(seq);
    } else if ([action isEqualToString:@"paste"]) {
        ferryWriteAndOptionallyPaste(dict, YES);
    } else if ([action isEqualToString:@"copy"]) {
        ferryWriteAndOptionallyPaste(dict, NO);
    } else if ([action isEqualToString:@"requestAccessibility"]) {
        NSDictionary *opts = @{(id)kAXTrustedCheckOptionPrompt: @YES};
        AXIsProcessTrustedWithOptions((CFDictionaryRef)opts);
        NSURL *prefURL = [NSURL URLWithString:@"x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"];
        if (prefURL != nil) {
            [[NSWorkspace sharedWorkspace] openURL:prefURL];
        }
    } else if ([action isEqualToString:@"getMeta"]) {
        ferryQuickSyncMetaJS();
    } else if ([action isEqualToString:@"syncExpandRules"]) {
        ferryQuickRefreshExpandRules();
        ferryQuickSyncMetaJS();
    } else if ([action isEqualToString:@"retryExpandTap"]) {
        if (!AXIsProcessTrusted()) {
            NSDictionary *opts = @{(id)kAXTrustedCheckOptionPrompt: @YES};
            AXIsProcessTrustedWithOptions((CFDictionaryRef)opts);
            NSURL *prefURL = [NSURL URLWithString:@"x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"];
            if (prefURL != nil) {
                [[NSWorkspace sharedWorkspace] openURL:prefURL];
            }
            ferryQuickSyncMetaJS();
        } else {
            ferryEnsureExpandTapOnMain();
            ferryQuickRefreshExpandRules();
            ferryQuickSyncMetaJS();
            if (gExpandTap != NULL && CGEventTapIsEnabled(gExpandTap)) {
                ferryQuickEvalToast(@"全局打字展开已激活");
            } else {
                ferryQuickEvalToast(@"CGEventTap 启动受限，请重新勾选辅助功能权限");
            }
        }
    }
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    ferryQuickSyncMetaJS();
}

- (void)windowDidResignKey:(NSNotification *)notification {
    if (gPanel == nil || ![gPanel isVisible]) return;
    if ((CFAbsoluteTimeGetCurrent() - gShownAt) < 0.22) return;
    ferryQuickHideOnMain();
}

- (void)handleExternalSpaceOrAppChange:(NSNotification *)note {
    if (gExpandBuf != nil && gExpandBuf.length > 0) {
        [gExpandBuf setString:@""];
    }
    if (gPanel == nil || ![gPanel isVisible]) return;
    NSString *name = note.name;
    // Space switch, screen sleep, or session lock ALWAYS dismiss immediately
    if ([name isEqualToString:NSWorkspaceActiveSpaceDidChangeNotification] ||
        [name isEqualToString:NSWorkspaceScreensDidSleepNotification] ||
        [name isEqualToString:NSWorkspaceSessionDidResignActiveNotification] ||
        [name isEqualToString:NSApplicationDidChangeScreenParametersNotification]) {
        ferryQuickHideOnMain();
        return;
    }
    // Switching foreground app (Cmd+Tab, Dock, Spotlight, other screen app)
    if ((CFAbsoluteTimeGetCurrent() - gShownAt) < 0.25) return;
    ferryQuickHideOnMain();
}

- (void)pollPasteboard:(NSTimer *)timer {
    if (gSuppressClipObserver) return;
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    NSInteger cc = pb.changeCount;
    if (cc == gLastChangeCount) return;
    gLastChangeCount = cc;
    if (cc == gIgnoredChangeCount) return;

    NSArray<NSPasteboardType> *types = pb.types;
    for (NSString *t in types) {
        if ([t isEqualToString:@"org.nspasteboard.ConcealedType"] ||
            [t isEqualToString:@"org.nspasteboard.TransientType"] ||
            [t isEqualToString:@"com.agilebits.onepassword"]) {
            return;
        }
    }

    NSRunningApplication *front = [[NSWorkspace sharedWorkspace] frontmostApplication];
    NSString *appName = front.localizedName ?: @"";
    NSString *bundleID = front.bundleIdentifier ?: @"";

    NSMutableDictionary *payload = [NSMutableDictionary dictionary];
    if (appName.length > 0) payload[@"source_app"] = appName;
    if (bundleID.length > 0) payload[@"source_bundle_id"] = bundleID;

    NSString *iconKey = bundleID.length > 0 ? bundleID : appName;
    if (iconKey.length > 0 && ![gSentIconBundles containsObject:iconKey]) {
        NSString *iconB64 = ferryEncodeAppIconPNG(front);
        if (iconB64 != nil) {
            payload[@"source_icon_b64"] = iconB64;
            [gSentIconBundles addObject:iconKey];
        }
    }

    // 1. Check File URL first
    NSString *fileUrlStr = [pb stringForType:NSPasteboardTypeFileURL];
    if (fileUrlStr.length > 0) {
        NSURL *fu = [NSURL URLWithString:fileUrlStr];
        if (fu != nil && fu.isFileURL && fu.path.length > 0) {
            NSDictionary *attrs = [[NSFileManager defaultManager] attributesOfItemAtPath:fu.path error:nil];
            unsigned long long sz = [attrs fileSize];
            payload[@"kind"] = @"file";
            payload[@"file_name"] = fu.lastPathComponent ?: @"file";
            payload[@"file_path"] = fu.path;
            payload[@"file_size"] = @(sz);
            NSData *jd = [NSJSONSerialization dataWithJSONObject:payload options:0 error:nil];
            if (jd != nil) {
                NSString *js = [[NSString alloc] initWithData:jd encoding:NSUTF8StringEncoding];
                ferryQuickOnClipCaptured([js UTF8String]);
                [js release];
            }
            return;
        }
    }

    // 2. Check Image (PNG / TIFF) with 0.001ms PNG IHDR fast path:
    NSString *plainText = [pb stringForType:NSPasteboardTypeString];
    NSData *pngData = [pb dataForType:NSPasteboardTypePNG];
    NSData *tiffData = (pngData == nil) ? [pb dataForType:NSPasteboardTypeTIFF] : nil;
    BOOL hasRichDocText = ([pb dataForType:NSPasteboardTypeRTF] != nil);
    BOOL plainIsEmptyOrShortTag = (plainText == nil || plainText.length == 0 ||
                                   (plainText.length < 260 && [plainText rangeOfString:@"\n"].location == NSNotFound));
    if ((pngData != nil || tiffData != nil) && !hasRichDocText && plainIsEmptyOrShortTag) {
        NSData *pngCopy = pngData ? [pngData copy] : nil;
        NSData *tiffCopy = (pngData == nil && tiffData != nil) ? [tiffData copy] : nil;
        NSMutableDictionary *asyncPayload = [payload mutableCopy];
        dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
            @autoreleasepool {
                NSData *finalPng = nil;
                NSInteger imgW = 0, imgH = 0;

                if (pngCopy != nil && ferryReadPNGDimensions(pngCopy, &imgW, &imgH)) {
                    // Ultra-fast path: already PNG, zero pixel decoding!
                    finalPng = pngCopy;
                } else {
                    NSData *rawImg = pngCopy ?: tiffCopy;
                    NSBitmapImageRep *rep = [NSBitmapImageRep imageRepWithData:rawImg];
                    if (rep != nil) {
                        imgW = rep.pixelsWide;
                        imgH = rep.pixelsHigh;
                        finalPng = pngCopy ?: [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
                    }
                }

                if (finalPng != nil && finalPng.length > 0 && finalPng.length <= 10 * 1024 * 1024) {
                    asyncPayload[@"kind"] = @"image";
                    asyncPayload[@"image_base64"] = [finalPng base64EncodedStringWithOptions:0];
                    if (imgW > 0) asyncPayload[@"width"] = @(imgW);
                    if (imgH > 0) asyncPayload[@"height"] = @(imgH);
                    NSData *jd = [NSJSONSerialization dataWithJSONObject:asyncPayload options:0 error:nil];
                    if (jd != nil) {
                        NSString *js = [[NSString alloc] initWithData:jd encoding:NSUTF8StringEncoding];
                        ferryQuickOnClipCaptured([js UTF8String]);
                        [js release];
                    }
                }
                if (pngCopy != nil) [pngCopy release];
                if (tiffCopy != nil) [tiffCopy release];
                [asyncPayload release];
            }
        });
        return;
    }

    // 3. Plain text / URL
    if (plainText != nil && plainText.length > 0 && plainText.length <= 512 * 1024) {
        payload[@"text"] = plainText;
        NSData *jd = [NSJSONSerialization dataWithJSONObject:payload options:0 error:nil];
        if (jd != nil) {
            NSString *js = [[NSString alloc] initWithData:jd encoding:NSUTF8StringEncoding];
            ferryQuickOnClipCaptured([js UTF8String]);
            [js release];
        }
    }
}
@end

void ferryQuickCopyImageURL(const char *imageURL) {
    if (imageURL == NULL) return;
    NSString *urlStr = [[NSString alloc] initWithUTF8String:imageURL];
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        @autoreleasepool {
            NSURL *u = [NSURL URLWithString:urlStr];
            [urlStr release];
            if (u == nil) return;
            NSData *pngData = [NSData dataWithContentsOfURL:u];
            if (pngData == nil || pngData.length == 0) return;
            NSImage *img = [[NSImage alloc] initWithData:pngData];
            NSData *tiffData = (img != nil) ? [[img TIFFRepresentation] retain] : nil;
            if (img != nil) [img release];
            [pngData retain];
            dispatch_async(dispatch_get_main_queue(), ^{
                ferryWritePreparedImageToPasteboard(pngData, tiffData);
                [pngData release];
                if (tiffData != nil) [tiffData release];
            });
        }
    });
}

void ferryQuickStart(const char *panelURL) {
    NSString *urlStr = panelURL ? [[NSString alloc] initWithUTF8String:panelURL] : nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gController != nil) {
            if (urlStr != nil) [urlStr release];
            return;
        }
        gPanelURL = urlStr; // owned
        gController = [[FerryQuickController alloc] init];
        gSentIconBundles = [[NSMutableSet alloc] init];
        gLastChangeCount = [NSPasteboard generalPasteboard].changeCount;

        NSNotificationCenter *wsNC = [[NSWorkspace sharedWorkspace] notificationCenter];
        [wsNC addObserver:gController selector:@selector(handleExternalSpaceOrAppChange:) name:NSWorkspaceActiveSpaceDidChangeNotification object:nil];
        [wsNC addObserver:gController selector:@selector(handleExternalSpaceOrAppChange:) name:NSWorkspaceDidActivateApplicationNotification object:nil];
        [wsNC addObserver:gController selector:@selector(handleExternalSpaceOrAppChange:) name:NSWorkspaceScreensDidSleepNotification object:nil];
        [wsNC addObserver:gController selector:@selector(handleExternalSpaceOrAppChange:) name:NSWorkspaceSessionDidResignActiveNotification object:nil];
        [[NSNotificationCenter defaultCenter] addObserver:gController selector:@selector(handleExternalSpaceOrAppChange:) name:NSApplicationDidChangeScreenParametersNotification object:nil];

        ferryRegisterGlobalHotkey();
        ferryEnsureExpandTapOnMain();
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1200 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
            ferryQuickEnsurePanel();
        });

        gClipTimer = [[NSTimer scheduledTimerWithTimeInterval:0.25
                                                       target:gController
                                                     selector:@selector(pollPasteboard:)
                                                     userInfo:nil
                                                      repeats:YES] retain];
    });
}

void ferryQuickToggle(void) {
    dispatch_async(dispatch_get_main_queue(), ^{ ferryQuickToggleOnMain(); });
}

void ferryQuickShow(void) {
    dispatch_async(dispatch_get_main_queue(), ^{ ferryQuickShowOnMain(); });
}

void ferryQuickHide(void) {
    dispatch_async(dispatch_get_main_queue(), ^{ ferryQuickHideOnMain(); });
}

void ferryQuickSetExpandRules(const char *rulesJSON) {
    if (rulesJSON == NULL) return;
    NSString *jsonStr = [[NSString alloc] initWithUTF8String:rulesJSON];
    dispatch_async(dispatch_get_main_queue(), ^{
        NSData *d = [jsonStr dataUsingEncoding:NSUTF8StringEncoding];
        [jsonStr release];
        if (d == nil) return;
        id parsed = [NSJSONSerialization JSONObjectWithData:d options:0 error:nil];
        if (![parsed isKindOfClass:[NSArray class]]) return;
        NSArray *arr = (NSArray *)parsed;
        NSMutableArray<NSDictionary *> *clean = [NSMutableArray arrayWithCapacity:arr.count];
        for (id obj in arr) {
            if (![obj isKindOfClass:[NSDictionary class]]) continue;
            NSString *kw = [obj objectForKey:@"keyword"];
            NSString *tx = [obj objectForKey:@"text"];
            if ([kw isKindOfClass:[NSString class]] && [tx isKindOfClass:[NSString class]] && kw.length >= 2 && tx.length > 0) {
                [clean addObject:@{@"keyword": kw, @"text": tx}];
            }
        }
        if (gExpandRules != nil) [gExpandRules release];
        gExpandRules = [clean copy];
        if (gExpandRules.count > 0 && gExpandTap == NULL && AXIsProcessTrusted()) {
            ferryEnsureExpandTapOnMain();
        }
        ferryQuickSyncMetaJS();
    });
}

int ferryQuickExpandTapActive(void) {
    return (AXIsProcessTrusted() && gExpandTap != NULL && CFMachPortIsValid(gExpandTap) && CGEventTapIsEnabled(gExpandTap)) ? 1 : 0;
}

void ferryQuickTeardown(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        ferryQuickStopMouseMonitor();
        ferryStopExpandTapOnMain();
        if (gHotKeyRef != NULL) {
            UnregisterEventHotKey(gHotKeyRef);
            gHotKeyRef = NULL;
        }
        if (gClipTimer != nil) {
            [gClipTimer invalidate];
            [gClipTimer release];
            gClipTimer = nil;
        }
        if (gPanel != nil) {
            [gPanel orderOut:nil];
            [gPanel release];
            gPanel = nil;
        }
        if (gWebView != nil) {
            [gWebView release];
            gWebView = nil;
        }
        if (gController != nil) {
            [[[NSWorkspace sharedWorkspace] notificationCenter] removeObserver:gController];
            [[NSNotificationCenter defaultCenter] removeObserver:gController];
            [gController release];
            gController = nil;
        }
        if (gPrevApp != nil) {
            [gPrevApp release];
            gPrevApp = nil;
        }
    });
}

int ferryQuickAccessibilityGranted(void) {
    return AXIsProcessTrusted() ? 1 : 0;
}

const char *ferryQuickHotkeyLabel(void) {
    return gHotkeyLabel;
}


void ferryQuickNotifySyncResult(int ok, int count, const char *errMsg) {
    NSString *errStr = errMsg ? [NSString stringWithUTF8String:errMsg] : @"未知错误";
    dispatch_async(dispatch_get_main_queue(), ^{
        ferryQuickSyncMetaJS();
        if (ok) {
            ferryQuickEvalToast([NSString stringWithFormat:@"已同步 %d 条触发词", count]);
        } else {
            ferryQuickEvalToast([NSString stringWithFormat:@"同步触发词失败：%@", errStr]);
        }
    });
}
