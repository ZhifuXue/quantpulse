//go:build darwin

package main

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

var (
	darwinMu  sync.Mutex
	darwinCmd *exec.Cmd
)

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
const macCocoaWebKitScript = `
ObjC.import('Cocoa');
ObjC.import('WebKit');

var gTargetURL = '';
var gMainWindow = null;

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

var gUIDelegate = null;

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
        var rect = $.NSMakeRect(0, 0, 1440, 900);
        var win = $.NSWindow.alloc.initWithContentRectStyleMaskBackingDefer(
          rect, styleMask, $.NSBackingStoreBuffered, false
        );
        win.center;
        win.title = $('QuantPulse 脉动量化 — 全市场本地量化交易终端');
        win.minSize = $.NSMakeSize(1024, 680);

        var cfg = $.WKWebViewConfiguration.alloc.init;
        var webview = $.WKWebView.alloc.initWithFrameConfiguration(rect, cfg);
        gUIDelegate = $.QuantPulseWebUIDelegate.alloc.init;
        webview.UIDelegate = gUIDelegate;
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

func runPlatformNativeWindow(localURL string) {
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

	macBrowsers := []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
	}
	for _, bin := range macBrowsers {
		if _, statErr := os.Stat(bin); statErr == nil {
			bCmd := exec.Command(bin, "--app="+localURL, "--window-size=1440,900")
			if err := bCmd.Start(); err == nil {
				darwinMu.Lock()
				darwinCmd = bCmd
				darwinMu.Unlock()
				_ = bCmd.Wait()
				darwinMu.Lock()
				darwinCmd = nil
				darwinMu.Unlock()
				return
			}
		}
	}
	_ = exec.Command("open", localURL).Start()
	select {}
}
