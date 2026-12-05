Unicode true
!include "MUI2.nsh"
!include "x64.nsh"

!ifndef APP_KEY
  !define APP_KEY "DirSync"
!endif
!ifndef APP_DIR
  !define APP_DIR "$LOCALAPPDATA\Programs\DirSync"
!endif
!ifndef OUTPUT_SUFFIX
  !define OUTPUT_SUFFIX ""
!endif
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_KEY}"
!define WEBVIEW_KEY "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
!ifdef SIGNTOOL
  !uninstfinalize '"${SIGNTOOL}" sign /fd SHA256 /td SHA256 /tr http://timestamp.digicert.com /sha1 ${THUMBPRINT} "%1"' = 0
!endif

Name "DirSync"
OutFile "${REPO}\dist\DirSync_${VERSION}_windows_x64_setup${OUTPUT_SUFFIX}.exe"
InstallDir "${APP_DIR}"
RequestExecutionLevel user
Icon "${REPO}\src\icons\icon.ico"
UninstallIcon "${REPO}\src\icons\icon.ico"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "DirSync"
VIAddVersionKey "FileDescription" "DirSync installer"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "DirSync contributors"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Var SetupLock

!macro LockSetup
  System::Call 'kernel32::CreateMutexW(p 0, i 0, w "Local\${APP_KEY}.Setup") p .r0 ?e'
  Pop $1
  StrCpy $SetupLock $0
  StrCmp $0 0 setup_busy
  StrCmp $1 183 setup_busy setup_locked
  setup_busy:
    MessageBox MB_OK|MB_ICONEXCLAMATION "Another DirSync installation or removal is in progress." /SD IDOK
    SetErrorLevel 2
    Abort
  setup_locked:
!macroend

!macro CheckClosed
  FindWindow $0 "" "DirSync"
  StrCmp $0 0 +4
    MessageBox MB_OK|MB_ICONEXCLAMATION "Close DirSync and run this again." /SD IDOK
    SetErrorLevel 2
    Abort
!macroend

!macro CheckInstallRoot
  System::Call 'kernel32::GetFileAttributesW(w "$INSTDIR") i .r0'
  IntCmp $0 -1 install_root_ok
  IntOp $0 $0 & 0x410
  IntCmp $0 0x10 install_root_ok
  MessageBox MB_OK|MB_ICONSTOP "The DirSync installation folder is not a regular directory." /SD IDOK
  SetErrorLevel 2
  Abort
  install_root_ok:
!macroend

Function .onInit
  SetShellVarContext current
  !insertmacro LockSetup
  StrCpy $INSTDIR "${APP_DIR}"
  !insertmacro CheckInstallRoot
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "This installer requires 64-bit Windows." /SD IDOK
    SetErrorLevel 2
    Abort
  ${EndIf}
  SetRegView 32
  ReadRegStr $1 HKLM "${WEBVIEW_KEY}" "pv"
  ReadRegStr $2 HKCU "${WEBVIEW_KEY}" "pv"
  ${If} $1 == ""
  ${OrIf} $1 == "0.0.0.0"
    ${If} $2 == ""
    ${OrIf} $2 == "0.0.0.0"
      MessageBox MB_YESNO|MB_ICONEXCLAMATION|MB_DEFBUTTON2 "DirSync requires Microsoft Edge WebView2 Evergreen Runtime.$\r$\nOpen the Microsoft download page?" /SD IDNO IDNO +2
        ExecShell "open" "https://developer.microsoft.com/microsoft-edge/webview2/#download"
      SetErrorLevel 3
      Abort
    ${EndIf}
  ${EndIf}
  SetRegView 64
FunctionEnd

Section
  !insertmacro CheckClosed
  IfFileExists "$INSTDIR\DirSync.exe\*.*" invalid_entry
  IfFileExists "$INSTDIR\DirSync.previous.exe\*.*" invalid_entry
  IfFileExists "$INSTDIR\DirSync.pending.exe\*.*" invalid_entry
  SetOutPath "$INSTDIR"
  IfFileExists "$INSTDIR\DirSync.exe" have_current
  IfFileExists "$INSTDIR\DirSync.previous.exe" 0 stage
    ClearErrors
    Rename "$INSTDIR\DirSync.previous.exe" "$INSTDIR\DirSync.exe"
    IfErrors failed
    Goto stage
  have_current:
    Delete "$INSTDIR\DirSync.previous.exe"
  stage:
  ClearErrors
  File /oname=DirSync.pending.exe "${REPO}\bin\dirsync.exe"
  IfErrors failed
  IfFileExists "$INSTDIR\DirSync.exe" 0 publish
    ClearErrors
    Rename "$INSTDIR\DirSync.exe" "$INSTDIR\DirSync.previous.exe"
    IfErrors failed
  publish:
  ClearErrors
  Rename "$INSTDIR\DirSync.pending.exe" "$INSTDIR\DirSync.exe"
  IfErrors rollback
  Delete "$INSTDIR\DirSync.previous.exe"
  File "${REPO}\LICENSE"
  File "${REPO}\ui\public\third-party-notices.txt"
  File /oname=installer-notices.txt "${NSISDIR}\COPYING"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortCut "$SMPROGRAMS\${APP_KEY}.lnk" "$INSTDIR\DirSync.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "${APP_KEY}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "DirSync contributors"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\DirSync.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '$\"$INSTDIR\Uninstall.exe$\"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '$\"$INSTDIR\Uninstall.exe$\" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  Goto finished
  rollback:
    IfFileExists "$INSTDIR\DirSync.previous.exe" 0 failed
    Rename "$INSTDIR\DirSync.previous.exe" "$INSTDIR\DirSync.exe"
  failed:
    Delete "$INSTDIR\DirSync.pending.exe"
    MessageBox MB_OK|MB_ICONSTOP "DirSync could not be installed. Close DirSync and check that the install folder is writable." /SD IDOK
    SetErrorLevel 2
    Abort
  invalid_entry:
    MessageBox MB_OK|MB_ICONSTOP "The install folder contains a directory with a reserved DirSync filename." /SD IDOK
    SetErrorLevel 2
    Abort
  finished:
SectionEnd

Function un.onInit
  SetShellVarContext current
  !insertmacro LockSetup
  SetRegView 64
  StrCpy $INSTDIR "${APP_DIR}"
  !insertmacro CheckInstallRoot
FunctionEnd

Section "Uninstall"
  !insertmacro CheckClosed
  ClearErrors
  Delete "$INSTDIR\DirSync.exe"
  IfErrors locked
  Delete "$INSTDIR\DirSync.previous.exe"
  Delete "$INSTDIR\DirSync.pending.exe"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\third-party-notices.txt"
  Delete "$INSTDIR\installer-notices.txt"
  Delete "$SMPROGRAMS\${APP_KEY}.lnk"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  Goto removed
  locked:
    MessageBox MB_OK|MB_ICONSTOP "DirSync is in use. Close it and try again." /SD IDOK
    SetErrorLevel 2
    Abort
  removed:
SectionEnd
