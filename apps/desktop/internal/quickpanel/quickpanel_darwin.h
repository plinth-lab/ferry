#ifndef FERRY_QUICKPANEL_DARWIN_H
#define FERRY_QUICKPANEL_DARWIN_H

#include <stddef.h>

void ferryQuickStart(const char *panelURL);
void ferryQuickToggle(void);
void ferryQuickShow(void);
void ferryQuickHide(void);
void ferryQuickTeardown(void);
void ferryQuickCopyImageURL(const char *imageURL);
char *ferryQuickRecognizeOCRBytes(const void *data, size_t len);
int ferryQuickAccessibilityGranted(void);
const char *ferryQuickHotkeyLabel(void);

#endif
