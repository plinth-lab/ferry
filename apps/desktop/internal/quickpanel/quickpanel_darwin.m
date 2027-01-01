//go:build darwin

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <Carbon/Carbon.h>
#import <ApplicationServices/ApplicationServices.h>
#import <Vision/Vision.h>
#import <dispatch/dispatch.h>
#import "quickpanel_darwin.h"

extern void ferryQuickOnClipCaptured(const char *jsonStr);

@interface FerryQuickPanel : NSPanel
@end

@implementation FerryQuickPanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }
@end

@interface FerryQuickController : NSObject <WKScriptMessageHandler, WKNavigationDelegate>
- (void)pollPasteboard:(NSTimer *)timer;
@end

static FerryQuickPanel *gPanel = nil;
static WKWebView *gWebView = nil;
static FerryQuickController *gController = nil;
static NSString *gPanelURL = nil;
static NSRunningApplication *gPrevApp = nil;
static id gGlobalMouseMonitor = nil;
static NSTimer *gClipTimer = nil;
static NSInteger gLastChangeCount = -1;
static NSInteger gIgnoredChangeCount = -1;
static NSMutableSet<NSString *> *gSentIconBundles = nil;
static EventHotKeyRef gHotKeyRef = NULL;
static char gHotkeyLabel[32] = "⇧⌘V";

static void ferryQuickStopMouseMonitor(void) {
    if (gGlobalMouseMonitor != nil) {
        [NSEvent removeMonitor:gGlobalMouseMonitor];
        gGlobalMouseMonitor = nil;
    }
}

static void ferryQuickHideOnMain(void) {
    ferryQuickStopMouseMonitor();
    if (gPanel != nil && [gPanel isVisible]) {
        [gPanel orderOut:nil];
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
    [gPanel setCollectionBehavior:(NSWindowCollectionBehaviorCanJoinAllSpaces |
                                   NSWindowCollectionBehaviorFullScreenAuxiliary |
                                   NSWindowCollectionBehaviorTransient)];
    [gPanel setOpaque:NO];
    [gPanel setBackgroundColor:[NSColor clearColor]];
    [gPanel setHasShadow:YES];
    [gPanel setHidesOnDeactivate:NO];
    [gPanel setMovable:NO];
    [gPanel setReleasedWhenClosed:NO];

    WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
    WKUserContentController *ucc = [[WKUserContentController alloc] init];
    [ucc addScriptMessageHandler:gController name:@"ferryQuick"];
    cfg.userContentController = ucc;
    [ucc release];

    gWebView = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, frame.size.width, frame.size.height) configuration:cfg];
    [cfg release];
    [gWebView setAutoresizingMask:(NSViewWidthSizable | NSViewHeightSizable)];
    [gWebView setValue:@NO forKey:@"drawsBackground"];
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
        [gPanel setFrame:NSMakeRect(sf.origin.x, sf.origin.y, sf.size.width, 342) display:YES];
    }

    [gPanel makeKeyAndOrderFront:nil];
    if (gWebView != nil) {
        [gPanel makeFirstResponder:gWebView];
        [gWebView evaluateJavaScript:@"window.__ferryQuickOnShow && window.__ferryQuickOnShow()" completionHandler:nil];
    }

    ferryQuickStopMouseMonitor();
    gGlobalMouseMonitor = [NSEvent addGlobalMonitorForEventsMatchingMask:(NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown)
                                                                 handler:^(NSEvent *event) {
        if (gPanel == nil || ![gPanel isVisible]) return;
        NSPoint loc = [NSEvent mouseLocation];
        if (!NSPointInRect(loc, gPanel.frame)) {
            ferryQuickHideOnMain();
        }
    }];
}

static void ferryQuickToggleOnMain(void) {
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

    // Try Shift+Cmd+V first; if already occupied (e.g., Paste running), fall back to Option+Cmd+V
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
    // Last fallback: Ctrl+Shift+V
    st = RegisterEventHotKey(9, controlKey | shiftKey, hkID, GetApplicationEventTarget(), 0, &gHotKeyRef);
    if (st == noErr) {
        snprintf(gHotkeyLabel, sizeof(gHotkeyLabel), "⌃⇧V");
    }
}

static void ferryWriteAndOptionallyPaste(NSDictionary *msg, BOOL doPaste) {
    NSString *kind = [msg objectForKey:@"kind"];
    NSString *text = [msg objectForKey:@"text"];
    NSString *imageUrl = [msg objectForKey:@"imageUrl"];
    NSString *filePath = [msg objectForKey:@"filePath"];

    void (^finishPaste)(void) = ^{
        ferryQuickHideOnMain();
        if (!doPaste) return;

        if (gPrevApp != nil && !gPrevApp.terminated) {
            if (@available(macOS 14.0, *)) {
                [gPrevApp activateWithOptions:0];
            } else {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
                [gPrevApp activateWithOptions:NSApplicationActivateIgnoringOtherApps];
#pragma clang diagnostic pop
            }
        }
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(85 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
            if (!AXIsProcessTrusted()) return;
            CGEventSourceRef src = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
            CGEventRef down = CGEventCreateKeyboardEvent(src, (CGKeyCode)9, true);   // 'v'
            CGEventRef up   = CGEventCreateKeyboardEvent(src, (CGKeyCode)9, false);
            CGEventSetFlags(down, kCGEventFlagMaskCommand);
            CGEventSetFlags(up, kCGEventFlagMaskCommand);
            CGEventPost(kCGHIDEventTap, down);
            CGEventPost(kCGHIDEventTap, up);
            CFRelease(down);
            CFRelease(up);
            if (src != NULL) CFRelease(src);
        });
    };

    if ([kind isEqualToString:@"image"] && [imageUrl isKindOfClass:[NSString class]] && imageUrl.length > 0) {
        NSURL *u = [NSURL URLWithString:imageUrl];
        if (u != nil) {
            dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
                NSData *pngData = [NSData dataWithContentsOfURL:u];
                dispatch_async(dispatch_get_main_queue(), ^{
                    if (pngData != nil && pngData.length > 0) {
                        NSPasteboard *pb = [NSPasteboard generalPasteboard];
                        [pb clearContents];
                        [pb setData:pngData forType:NSPasteboardTypePNG];
                        gIgnoredChangeCount = pb.changeCount;
                        gLastChangeCount = pb.changeCount;
                    }
                    finishPaste();
                });
            });
            return;
        }
    }

    if ([kind isEqualToString:@"file"] && [filePath isKindOfClass:[NSString class]] && filePath.length > 0) {
        NSURL *fu = [NSURL fileURLWithPath:filePath];
        if (fu != nil) {
            NSPasteboard *pb = [NSPasteboard generalPasteboard];
            [pb clearContents];
            [pb writeObjects:@[fu]];
            gIgnoredChangeCount = pb.changeCount;
            gLastChangeCount = pb.changeCount;
            finishPaste();
            return;
        }
    }

    if ([text isKindOfClass:[NSString class]] && text.length > 0) {
        NSPasteboard *pb = [NSPasteboard generalPasteboard];
        [pb clearContents];
        [pb setString:text forType:NSPasteboardTypeString];
        gIgnoredChangeCount = pb.changeCount;
        gLastChangeCount = pb.changeCount;
    }
    finishPaste();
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


static NSString *ferryRecognizeImageOCR(NSData *imgData) {
    if (imgData == nil || imgData.length == 0) return nil;
    @autoreleasepool {
        VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithData:imgData options:@{}];
        if (handler == nil) return nil;

        __block NSMutableArray<NSString *> *lines = [NSMutableArray array];
        VNRecognizeTextRequest *req = [[VNRecognizeTextRequest alloc] initWithCompletionHandler:^(VNRequest *request, NSError *error) {
            if (error != nil || request.results == nil) return;
            for (VNRecognizedTextObservation *obs in request.results) {
                VNRecognizedText *top = [[obs topCandidates:1] firstObject];
                if (top != nil && top.string.length > 0) {
                    [lines addObject:top.string];
                }
            }
        }];
        req.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
        req.usesLanguageCorrection = YES;
        req.recognitionLanguages = @[@"zh-Hans", @"zh-Hant", @"en-US"];

        NSError *err = nil;
        [handler performRequests:@[req] error:&err];
        [req release];
        [handler release];

        if (lines.count == 0) return nil;
        NSString *joined = [lines componentsJoinedByString:@"\n"];
        if (joined.length > 6000) {
            joined = [joined substringToIndex:6000];
        }
        return [joined copy]; // caller releases
    }
}

@implementation FerryQuickController
- (void)userContentController:(WKUserContentController *)userContentController didReceiveScriptMessage:(WKScriptMessage *)message {
    if (![message.body isKindOfClass:[NSDictionary class]]) return;
    NSDictionary *dict = (NSDictionary *)message.body;
    NSString *action = [dict objectForKey:@"action"];
    if ([action isEqualToString:@"hide"]) {
        ferryQuickHideOnMain();
    } else if ([action isEqualToString:@"paste"]) {
        ferryWriteAndOptionallyPaste(dict, YES);
    } else if ([action isEqualToString:@"copy"]) {
        ferryWriteAndOptionallyPaste(dict, NO);
    } else if ([action isEqualToString:@"requestAccessibility"]) {
        NSDictionary *opts = @{(id)kAXTrustedCheckOptionPrompt: @YES};
        AXIsProcessTrustedWithOptions((CFDictionaryRef)opts);
    } else if ([action isEqualToString:@"getMeta"]) {
        BOOL trusted = AXIsProcessTrusted();
        NSString *js = [NSString stringWithFormat:@"window.__ferryQuickSetMeta && window.__ferryQuickSetMeta(%s, '%s')",
                        trusted ? "true" : "false", gHotkeyLabel];
        [gWebView evaluateJavaScript:js completionHandler:nil];
    }
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    BOOL trusted = AXIsProcessTrusted();
    NSString *js = [NSString stringWithFormat:@"window.__ferryQuickSetMeta && window.__ferryQuickSetMeta(%s, '%s')",
                    trusted ? "true" : "false", gHotkeyLabel];
    [webView evaluateJavaScript:js completionHandler:nil];
}

- (void)pollPasteboard:(NSTimer *)timer {
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    NSInteger cc = pb.changeCount;
    if (cc == gLastChangeCount) return;
    gLastChangeCount = cc;
    if (cc == gIgnoredChangeCount) return;

    // Ignore concealed / transient password-manager pasteboard items (1Password, Keychain, etc.)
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

    // 1. Check File URL first (only when not accompanied by rich text string unless pure file copy)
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

    // 2. Check Image (PNG / TIFF) when no plain text string (screenshots, Copy Image in Chrome, etc.)
    NSString *plainText = [pb stringForType:NSPasteboardTypeString];
    NSData *pngData = [pb dataForType:NSPasteboardTypePNG];
    NSData *tiffData = (pngData == nil) ? [pb dataForType:NSPasteboardTypeTIFF] : nil;
    if ((pngData != nil || tiffData != nil) && (plainText == nil || plainText.length == 0)) {
        NSData *rawImg = pngData ?: tiffData;
        NSBitmapImageRep *rep = [NSBitmapImageRep imageRepWithData:rawImg];
        if (rep != nil) {
            NSData *finalPng = pngData ?: [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
            if (finalPng != nil && finalPng.length > 0 && finalPng.length <= 10 * 1024 * 1024) {
                payload[@"kind"] = @"image";
                payload[@"image_base64"] = [finalPng base64EncodedStringWithOptions:0];
                payload[@"width"] = @(rep.pixelsWide);
                payload[@"height"] = @(rep.pixelsHigh);
                NSMutableDictionary *asyncPayload = [payload mutableCopy];
                NSData *ocrData = [finalPng copy];
                dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
                    NSString *ocr = ferryRecognizeImageOCR(ocrData);
                    if (ocr != nil && ocr.length > 0) {
                        asyncPayload[@"ocr_text"] = ocr;
                    }
                    if (ocr != nil) [ocr release];
                    [ocrData release];
                    NSData *jd = [NSJSONSerialization dataWithJSONObject:asyncPayload options:0 error:nil];
                    [asyncPayload release];
                    if (jd != nil) {
                        NSString *js = [[NSString alloc] initWithData:jd encoding:NSUTF8StringEncoding];
                        ferryQuickOnClipCaptured([js UTF8String]);
                        [js release];
                    }
                });
                return;
            }
        }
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

        ferryRegisterGlobalHotkey();
        // Pre-warm panel lazily after 1.5s so first hotkey press is instant (<30ms)
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1500 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
            ferryQuickEnsurePanel();
        });

        gClipTimer = [[NSTimer scheduledTimerWithTimeInterval:0.55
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

void ferryQuickTeardown(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        ferryQuickStopMouseMonitor();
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
