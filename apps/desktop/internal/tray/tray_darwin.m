//go:build darwin

#import <Cocoa/Cocoa.h>
#import <dispatch/dispatch.h>
#import "tray_darwin.h"

extern void ferryTrayOnShow(void);
extern void ferryTrayOnToggleSysProxy(void);
extern void ferryTrayOnOpenWeb(void);
extern void ferryTrayOnQuit(void);

@interface FerryTrayDelegate : NSObject
- (void)onShow:(id)sender;
- (void)onToggleSysProxy:(id)sender;
- (void)onOpenWeb:(id)sender;
- (void)onQuit:(id)sender;
@end

@implementation FerryTrayDelegate
- (void)onShow:(id)sender { ferryTrayOnShow(); }
- (void)onToggleSysProxy:(id)sender { ferryTrayOnToggleSysProxy(); }
- (void)onOpenWeb:(id)sender { ferryTrayOnOpenWeb(); }
- (void)onQuit:(id)sender { ferryTrayOnQuit(); }
@end

static NSStatusItem *gStatusItem = nil;
static FerryTrayDelegate *gDelegate = nil;

void ferryTraySetup(const void *iconBytes, int iconLen) {
    // Allocate retained NSData owned until main-queue block finishes (safe under MRC)
    NSData *iconData = nil;
    if (iconBytes != NULL && iconLen > 0) {
        iconData = [[NSData alloc] initWithBytes:iconBytes length:(NSUInteger)iconLen];
    }
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gStatusItem != nil) {
            if (iconData != nil) {
                [iconData release];
            }
            return;
        }
        gDelegate = [[FerryTrayDelegate alloc] init];
        // statusItemWithLength returns an autoreleased object; MUST retain under MRC!
        gStatusItem = [[[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength] retain];
        if ([gStatusItem respondsToSelector:@selector(setVisible:)]) {
            [gStatusItem setVisible:YES];
        }
        if (gStatusItem.button != nil) {
            BOOL iconApplied = NO;
            if (iconData != nil) {
                NSImage *img = [[NSImage alloc] initWithData:iconData];
                if (img != nil) {
                    [img setSize:NSMakeSize(18, 18)];
                    [img setTemplate:YES];
                    gStatusItem.button.image = img;
                    gStatusItem.button.imagePosition = NSImageOnly;
                    [img release];
                    iconApplied = YES;
                }
            }
            if (!iconApplied) {
                gStatusItem.button.title = @"F";
            }
            gStatusItem.button.toolTip = @"Ferry 网络与效率工作台";
        }
        if (iconData != nil) {
            [iconData release];
        }

        NSMenu *menu = [[NSMenu alloc] initWithTitle:@"Ferry"];

        NSMenuItem *itemShow = [[NSMenuItem alloc] initWithTitle:@"打开 Ferry 主面板" action:@selector(onShow:) keyEquivalent:@""];
        itemShow.target = gDelegate;
        [menu addItem:itemShow];
        [itemShow release];

        NSMenuItem *itemSys = [[NSMenuItem alloc] initWithTitle:@"切换系统代理" action:@selector(onToggleSysProxy:) keyEquivalent:@""];
        itemSys.target = gDelegate;
        [menu addItem:itemSys];
        [itemSys release];

        NSMenuItem *itemWeb = [[NSMenuItem alloc] initWithTitle:@"在浏览器中打开控制台" action:@selector(onOpenWeb:) keyEquivalent:@""];
        itemWeb.target = gDelegate;
        [menu addItem:itemWeb];
        [itemWeb release];

        [menu addItem:[NSMenuItem separatorItem]];

        NSMenuItem *itemQuit = [[NSMenuItem alloc] initWithTitle:@"退出 Ferry 面板（后台内核保持运行）" action:@selector(onQuit:) keyEquivalent:@"q"];
        itemQuit.target = gDelegate;
        [menu addItem:itemQuit];
        [itemQuit release];

        gStatusItem.menu = menu;
        [menu release];
    });
}

void ferryTraySetHideOnClose(int hide) {
    dispatch_async(dispatch_get_main_queue(), ^{
        SEL sel = NSSelectorFromString(@"setHideOnClose:");
        for (NSWindow *win in [NSApp windows]) {
            id del = [win delegate];
            if (del != nil && [del respondsToSelector:sel]) {
                [del setValue:@(hide != 0) forKey:@"hideOnClose"];
            }
        }
    });
}

void ferryTrayActivateApp(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp activateIgnoringOtherApps:YES];
    });
}

void ferryTrayTeardown(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gStatusItem != nil) {
            [[NSStatusBar systemStatusBar] removeStatusItem:gStatusItem];
            [gStatusItem release];
            gStatusItem = nil;
        }
        if (gDelegate != nil) {
            [gDelegate release];
            gDelegate = nil;
        }
    });
}
