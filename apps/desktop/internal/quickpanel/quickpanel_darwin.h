#ifndef FERRY_QUICKPANEL_DARWIN_H
#define FERRY_QUICKPANEL_DARWIN_H

void ferryQuickStart(const char *panelURL);
void ferryQuickToggle(void);
void ferryQuickShow(void);
void ferryQuickHide(void);
void ferryQuickTeardown(void);
int ferryQuickAccessibilityGranted(void);
const char *ferryQuickHotkeyLabel(void);

#endif
