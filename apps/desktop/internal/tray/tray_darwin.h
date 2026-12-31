#ifndef FERRY_TRAY_DARWIN_H
#define FERRY_TRAY_DARWIN_H

void ferryTraySetup(const void *iconBytes, int iconLen);
void ferryTrayTeardown(void);
void ferryTrayActivateApp(void);
void ferryTraySetHideOnClose(int hide);

#endif
