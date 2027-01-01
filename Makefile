APP := ferry
VERSION ?= 0.2.0
GO ?= $(shell if [ -x "$$HOME/sdk/go1.27.3/go/bin/go" ]; then echo "$$HOME/sdk/go1.27.3/go/bin/go"; elif [ -x "$$HOME/sdk/go/bin/go" ]; then echo "$$HOME/sdk/go/bin/go"; else which go; fi)
WAILS ?= $(shell which wails 2>/dev/null || echo /usr/local/var/www/bingniao/go/bin/wails)
TAGS := with_gvisor
LDFLAGS := -s -w -X main.version=$(VERSION)
DIST := dist
FERRY_CODESIGN_ID ?= -

.PHONY: frontend build build-relay build-desktop build-ios-xcframework build-ios-sim install-local test clean

frontend:
	cd apps/desktop/frontend && npm run build
	rm -rf web/dist && mkdir -p web/dist
	cp -R apps/desktop/frontend/dist/. web/dist/

build: frontend
	@mkdir -p $(DIST)
	CGO_ENABLED=0 $(GO) build -trimpath -tags "$(TAGS)" -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP) ./cmd/ferry

build-relay:
	@mkdir -p $(DIST)
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/ferry-relay ./cmd/ferry-relay

build-desktop: frontend
	cd apps/desktop && mkdir -p build/bin/Ferry.app/Contents/MacOS build/bin/Ferry.app/Contents/Resources && cp -f build/darwin/iconfile.icns build/bin/Ferry.app/Contents/Resources/iconfile.icns && CGO_ENABLED=1 CGO_LDFLAGS="-framework UniformTypeIdentifiers" $(GO) build -tags "desktop,production" -ldflags "-s -w" -o build/bin/Ferry.app/Contents/MacOS/Ferry . && codesign --force --deep --sign "$(FERRY_CODESIGN_ID)" build/bin/Ferry.app

install-local: build build-desktop
	@mkdir -p "$$HOME/.local/ferry/bin"
	@cp "$(DIST)/$(APP)" "$$HOME/.local/ferry/bin/$(APP).new"
	@chmod +x "$$HOME/.local/ferry/bin/$(APP).new"
	@mv "$$HOME/.local/ferry/bin/$(APP).new" "$$HOME/.local/ferry/bin/$(APP)"
	@if [ -f "/Library/LaunchDaemons/com.ferry.daemon.plist" ]; then \
	    if curl -fsS -X POST "http:"//127.0.0.1:19090/api/restart >/dev/null 2>&1; then \
	      echo "[OK] Triggered zero-sudo self-restart on system LaunchDaemon"; \
	    else \
	      echo "[INFO] Detected system LaunchDaemon; first-time upgrade restart via: sudo launchctl kickstart -k system/com.ferry.daemon"; \
	    fi; \
	  else \
	    "$$HOME/.local/ferry/bin/$(APP)" autostart on --data-dir "$$HOME/.config/ferry"; \
	    UID_NUM=$$(id -u); \
	    if launchctl print "gui/$$UID_NUM/com.ferry.daemon" >/dev/null 2>&1; then \
	      launchctl kickstart -k "gui/$$UID_NUM/com.ferry.daemon"; \
	    else \
	      launchctl bootstrap "gui/$$UID_NUM" "$$HOME/Library/LaunchAgents/com.ferry.daemon.plist"; \
	      launchctl kickstart -k "gui/$$UID_NUM/com.ferry.daemon"; \
	    fi; \
	  fi
	@APP_DST="/Applications/Ferry.app"; \
	  if [ ! -w "/Applications" ]; then APP_DST="$$HOME/Applications/Ferry.app"; mkdir -p "$$HOME/Applications"; fi; \
	  WAS_RUNNING=0; \
	  if pgrep -f "Ferry.app/Contents/MacOS/Ferry" >/dev/null 2>&1; then WAS_RUNNING=1; pkill -TERM -f "Ferry.app/Contents/MacOS/Ferry" || true; sleep 0.6; fi; \
	  rm -rf "$$APP_DST" && cp -R "apps/desktop/build/bin/Ferry.app" "$$APP_DST"; \
	  "$$HOME/.local/ferry/bin/$(APP)" autostart on --data-dir "$$HOME/.config/ferry" >/dev/null 2>&1 || true; \
	  if [ "$$WAS_RUNNING" = "1" ]; then open -g -a "$$APP_DST" --args --hidden; fi
	@echo "[OK] Installed ferry daemon & Ferry.app"

build-ios-xcframework:
	./scripts/build_ios_xcframework.sh

build-ios-sim:
	IOS_TARGET=iossimulator/arm64 ./scripts/build_ios_xcframework.sh
	xcodebuild -project apps/ios/Ferry.xcodeproj -target Ferry -configuration Debug -sdk iphonesimulator ARCHS=arm64 ONLY_ACTIVE_ARCH=NO CODE_SIGNING_ALLOWED=NO build

test:
	CGO_ENABLED=0 $(GO) test -tags "$(TAGS)" ./...

clean:
	rm -rf $(DIST) apps/desktop/build/bin
