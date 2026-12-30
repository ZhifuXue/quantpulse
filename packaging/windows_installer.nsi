Unicode true
!include "MUI2.nsh"

!ifndef APP_VERSION
  !define APP_VERSION "1.5.10"
!endif

Name "QuantPulse 脉动量化 ${APP_VERSION}"
OutFile "${OUT_FILE}"
InstallDir "$LOCALAPPDATA\Programs\QuantPulse"
InstallDirRegKey HKCU "Software\QuantPulse" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma

!define MUI_ICON "${ICO_FILE}"
!define MUI_UNICON "${ICO_FILE}"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\QuantPulse.exe"
!define MUI_FINISHPAGE_RUN_TEXT "启动 QuantPulse 脉动量化终端"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "English"

Section "QuantPulse" SecMain
  ; Gracefully close ONLY QuantPulse.exe (NEVER pass /T, which would kill a child installer during OTA!)
  nsExec::ExecToLog 'taskkill /IM QuantPulse.exe'
  Sleep 800
  nsExec::ExecToLog 'taskkill /F /IM QuantPulse.exe'
  Sleep 400

  ; Zero-bloat rollback-safe atomic overwrite: NEVER touch %USERPROFILE%\.quantpulse
  SetOverwrite on
  SetOutPath "$INSTDIR"
  Delete "$INSTDIR\QuantPulse.exe.old"
  Delete "$INSTDIR\QuantPulse.exe.bak"
  ClearErrors
  IfFileExists "$INSTDIR\QuantPulse.exe" 0 +2
    Rename "$INSTDIR\QuantPulse.exe" "$INSTDIR\QuantPulse.exe.bak"
  ClearErrors
  File "/oname=QuantPulse.exe" "${BIN_FILE}"
  IfErrors extract_fail
  IfFileExists "$INSTDIR\QuantPulse.exe" extract_ok extract_fail

extract_fail:
  ; Roll back previous executable so user NEVER sees "应用程序不存在"!
  IfFileExists "$INSTDIR\QuantPulse.exe.bak" 0 +2
    Rename "$INSTDIR\QuantPulse.exe.bak" "$INSTDIR\QuantPulse.exe"
  SetErrorLevel 1
  Goto post_extract

extract_ok:
  Delete "$INSTDIR\QuantPulse.exe.bak"

post_extract:
  File "/oname=README.md" "${README_FILE}"

  WriteRegStr HKCU "Software\QuantPulse" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\QuantPulse" "DisplayName" "QuantPulse 脉动量化"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\QuantPulse" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\QuantPulse" "Publisher" "QuantPulse Open Source (MIT)"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\QuantPulse" "DisplayIcon" "$INSTDIR\QuantPulse.exe"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\QuantPulse" "UninstallString" '"$INSTDIR\Uninstall QuantPulse.exe"'

  CreateDirectory "$SMPROGRAMS\QuantPulse"
  CreateShortcut "$SMPROGRAMS\QuantPulse\QuantPulse 脉动量化.lnk" "$INSTDIR\QuantPulse.exe" "" "$INSTDIR\QuantPulse.exe" 0
  CreateShortcut "$SMPROGRAMS\QuantPulse\卸载 QuantPulse.lnk" "$INSTDIR\Uninstall QuantPulse.exe"
  CreateShortcut "$DESKTOP\QuantPulse 脉动量化.lnk" "$INSTDIR\QuantPulse.exe" "" "$INSTDIR\QuantPulse.exe" 0

  WriteUninstaller "$INSTDIR\Uninstall QuantPulse.exe"
SectionEnd

Function .onInstSuccess
  ; Note: During /S silent OTA, the PowerShell updater script owns the SINGLE verified relaunch with exact
  ; runtime flags & health probe — never double-launch here! Interactive Setup uses MUI_FINISHPAGE_RUN.
FunctionEnd

Section "Uninstall"
  ; Note: %USERPROFILE%\.quantpulse (encrypted API keys, custom scripts, bots & audit logs) is intentionally preserved
  Delete "$DESKTOP\QuantPulse 脉动量化.lnk"
  RMDir /r "$SMPROGRAMS\QuantPulse"
  RMDir /r "$INSTDIR"
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\QuantPulse"
  DeleteRegKey HKCU "Software\QuantPulse"
SectionEnd
