//go:build darwin

package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

var (
	darwinMu  sync.Mutex
	darwinCmd *exec.Cmd
)

func showFatalPlatformError(title, msg string) {
	log.Printf("FATAL [%s]: %s", title, msg)
}

func tryFocusExistingWindow() bool {
	return false
}

func closePlatformNativeWindow() {
	darwinMu.Lock()
	cmd := darwinCmd
	darwinCmd = nil
	darwinMu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		time.Sleep(120 * time.Millisecond)
		_ = cmd.Process.Kill()
	}
}

// Native macOS Cocoa NSWindow + WKWebView via built-in JXA Objective-C Bridge (zero Xcode/CGO required).
// Handles BOTH target="_blank" (WKUIDelegate) and direct external links (WKNavigationDelegate) cleanly in Safari/Chrome.
const macCocoaWebKitScript = `
ObjC.import('Cocoa');
ObjC.import('WebKit');

var gTargetURL = '';
var gMainWindow = null;

function isLocalURL(urlStr) {
  if (!urlStr) return true;
  return urlStr.indexOf('http://127.0.0.1') === 0 ||
         urlStr.indexOf('http://localhost') === 0 ||
         urlStr.indexOf('about:') === 0 ||
         urlStr.indexOf('blob:') === 0 ||
         urlStr.indexOf('data:') === 0;
}

ObjC.registerSubclass({
  name: 'QuantPulseWebUIDelegate',
  superclass: 'NSObject',
  protocols: ['WKUIDelegate'],
  methods: {
    'webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:': {
      types: ['id', ['id', 'id', 'id', 'id']],
      implementation: function(webView, cfg, navAction, features) {
        try {
          var req = navAction.request;
          if (req && req.URL) {
            $.NSWorkspace.sharedWorkspace.openURL(req.URL);
          }
        } catch (e) {}
        return null;
      }
    }
  }
});

ObjC.registerSubclass({
  name: 'QuantPulseWebNavDelegate',
  superclass: 'NSObject',
  protocols: ['WKNavigationDelegate'],
  methods: {
    'webView:decidePolicyForNavigationAction:decisionHandler:': {
      types: ['void', ['id', 'id', 'id']],
      implementation: function(webView, navAction, decisionHandler) {
        try {
          var req = navAction.request;
          if (req && req.URL) {
            var u = ObjC.unwrap(req.URL.absoluteString);
            if (u && !isLocalURL(u)) {
              $.NSWorkspace.sharedWorkspace.openURL(req.URL);
              decisionHandler(0); // WKNavigationActionPolicyCancel
              return;
            }
          }
        } catch (e) {}
        decisionHandler(1); // WKNavigationActionPolicyAllow
      }
    }
  }
});

var gUIDelegate = null;
var gNavDelegate = null;

ObjC.registerSubclass({
  name: 'QuantPulseAppDelegate',
  superclass: 'NSObject',
  methods: {
    'applicationDidFinishLaunching:': {
      types: ['void', ['id']],
      implementation: function(notification) {
        var app = $.NSApplication.sharedApplication;
        app.setActivationPolicy($.NSApplicationActivationPolicyRegular);

        var menubar = $.NSMenu.alloc.init;
        var appMenuItem = $.NSMenuItem.alloc.init;
        menubar.addItem(appMenuItem);
        var appMenu = $.NSMenu.alloc.initWithTitle($('QuantPulse'));
        appMenu.addItemWithTitleActionKeyEquivalent($('关于 QuantPulse 脉动量化'), 'orderFrontStandardAboutPanel:', $(''));
        appMenu.addItem($.NSMenuItem.separatorItem);
        appMenu.addItemWithTitleActionKeyEquivalent($('隐藏 QuantPulse'), 'hide:', $('h'));
        appMenu.addItemWithTitleActionKeyEquivalent($('退出 QuantPulse'), 'terminate:', $('q'));
        appMenuItem.setSubmenu(appMenu);

        var editMenuItem = $.NSMenuItem.alloc.init;
        menubar.addItem(editMenuItem);
        var editMenu = $.NSMenu.alloc.initWithTitle($('编辑'));
        editMenu.addItemWithTitleActionKeyEquivalent($('撤销'), 'undo:', $('z'));
        editMenu.addItemWithTitleActionKeyEquivalent($('重做'), 'redo:', $('Z'));
        editMenu.addItem($.NSMenuItem.separatorItem);
        editMenu.addItemWithTitleActionKeyEquivalent($('剪切'), 'cut:', $('x'));
        editMenu.addItemWithTitleActionKeyEquivalent($('复制'), 'copy:', $('c'));
        editMenu.addItemWithTitleActionKeyEquivalent($('粘贴'), 'paste:', $('v'));
        editMenu.addItemWithTitleActionKeyEquivalent($('全选'), 'selectAll:', $('a'));
        editMenuItem.setSubmenu(editMenu);
        app.mainMenu = menubar;

        var styleMask =
          $.NSWindowStyleMaskTitled |
          $.NSWindowStyleMaskClosable |
          $.NSWindowStyleMaskMiniaturizable |
          $.NSWindowStyleMaskResizable;
        var screenFrame = $.NSScreen.mainScreen ? $.NSScreen.mainScreen.visibleFrame : $.NSMakeRect(0, 0, 1440, 900);
        var winW = Math.min(1400, Math.max(960, Math.floor(screenFrame.size.width * 0.92)));
        var winH = Math.min(880, Math.max(660, Math.floor(screenFrame.size.height * 0.90)));
        var rect = $.NSMakeRect(0, 0, winW, winH);
        var win = $.NSWindow.alloc.initWithContentRectStyleMaskBackingDefer(
          rect, styleMask, $.NSBackingStoreBuffered, false
        );
        win.center;
        win.title = $('QuantPulse 脉动量化 — 全市场本地量化交易终端');
        win.minSize = $.NSMakeSize(960, 640);

        var cfg = $.WKWebViewConfiguration.alloc.init;
        var webview = $.WKWebView.alloc.initWithFrameConfiguration(rect, cfg);
        gUIDelegate = $.QuantPulseWebUIDelegate.alloc.init;
        gNavDelegate = $.QuantPulseWebNavDelegate.alloc.init;
        webview.UIDelegate = gUIDelegate;
        webview.navigationDelegate = gNavDelegate;
        webview.autoresizingMask = $.NSViewWidthSizable | $.NSViewHeightSizable;
        webview.loadRequest($.NSURLRequest.requestWithURL($.NSURL.URLWithString($(gTargetURL))));

        win.contentView = webview;
        win.makeKeyAndOrderFront(null);
        app.activateIgnoringOtherApps(true);
        gMainWindow = win;
      }
    },
    'applicationShouldTerminateAfterLastWindowClosed:': {
      types: ['bool', ['id']],
      implementation: function(sender) { return true; }
    }
  }
});

function run(argv) {
  gTargetURL = argv[0];
  var app = $.NSApplication.sharedApplication;
  app.delegate = $.QuantPulseAppDelegate.alloc.init;
  app.run;
}
`

func runPlatformNativeWindow(localURL, dataDir string) {
	cmd := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", macCocoaWebKitScript, localURL)
	if err := cmd.Start(); err == nil {
		darwinMu.Lock()
		darwinCmd = cmd
		darwinMu.Unlock()
		errW := cmd.Wait()
		darwinMu.Lock()
		darwinCmd = nil
		darwinMu.Unlock()
		if errW == nil {
			return
		}
	}

	profileDir := filepath.Join(dataDir, "browser-profile")
	if dataDir == "" {
		profileDir = filepath.Join(os.TempDir(), "quantpulse-browser-profile")
	}
	_ = os.MkdirAll(profileDir, 0o755)

	macBrowsers := []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
	}
	for _, bin := range macBrowsers {
		if _, statErr := os.Stat(bin); statErr == nil {
			started := time.Now()
			bCmd := exec.Command(
				bin,
				"--app="+localURL,
				"--user-data-dir="+profileDir,
				"--window-size=1280,820",
				"--no-first-run",
				"--no-default-browser-check",
			)
			if err := bCmd.Start(); err == nil {
				darwinMu.Lock()
				darwinCmd = bCmd
				darwinMu.Unlock()
				_ = bCmd.Wait()
				darwinMu.Lock()
				darwinCmd = nil
				darwinMu.Unlock()
				if time.Since(started) < 3*time.Second {
					select {}
				}
				return
			}
		}
	}
	_ = exec.Command("open", localURL).Start()
	select {}
}
