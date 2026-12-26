; Installs the padc desktop app for the current user, without administrator rights, so the app can
; replace its own executable when it updates.
;
;   makensis -DVERSION=0.4.0 -DAPP_EXE=<path> -DWEBVIEW2_SETUP=<path> -DOUTPUT=<path> installer.nsi

Unicode true
ManifestDPIAware true
RequestExecutionLevel user
SetCompressor /SOLID lzma

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"
!include "x64.nsh"

!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\padc-desktop"
!define WEBVIEW2_KEY "Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

Name "padc"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\padc"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "padc"
VIAddVersionKey "CompanyName" "padc"
VIAddVersionKey "FileDescription" "padc installer"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "Copyright (c) 2026 padc contributors"

!define MUI_ICON "..\..\..\winres\desktop.ico"
!define MUI_UNICON "..\..\..\winres\desktop.ico"
!define MUI_FINISHPAGE_RUN "$INSTDIR\padc-desktop.exe"

!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "Spanish"

LangString MSG_X64 ${LANG_ENGLISH} "padc needs 64-bit Windows."
LangString MSG_X64 ${LANG_SPANISH} "padc necesita Windows de 64 bits."
LangString MSG_CLOSE ${LANG_ENGLISH} "Close padc and try again."
LangString MSG_CLOSE ${LANG_SPANISH} "Cierra padc y vuelve a intentarlo."
LangString MSG_WEBVIEW ${LANG_ENGLISH} "Installing Microsoft WebView2..."
LangString MSG_WEBVIEW ${LANG_SPANISH} "Instalando Microsoft WebView2..."
LangString MSG_WEBVIEW_FAILED ${LANG_ENGLISH} "WebView2 could not be installed. padc needs it to open: install it from Microsoft's website."
LangString MSG_WEBVIEW_FAILED ${LANG_SPANISH} "No se pudo instalar WebView2. padc lo necesita para abrirse: instálalo desde la web de Microsoft."
LangString MSG_CLI_FAILED ${LANG_ENGLISH} "The padc command could not be set up. The app works, but AI agents will not find padc."
LangString MSG_CLI_FAILED ${LANG_SPANISH} "No se pudo configurar el comando padc. La app funciona, pero la IA no encontrará padc."

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "$(MSG_X64)" /SD IDOK
    Abort
  ${EndIf}
FunctionEnd

; Leaves "1" in $0 when WebView2 is installed for this user or for everyone.
Function HasWebView2
  ReadRegStr $1 HKLM "SOFTWARE\WOW6432Node\${WEBVIEW2_KEY}" "pv"
  ${If} $1 == ""
  ${OrIf} $1 == "0.0.0.0"
    ReadRegStr $1 HKCU "Software\${WEBVIEW2_KEY}" "pv"
  ${EndIf}
  StrCpy $0 "1"
  ${If} $1 == ""
  ${OrIf} $1 == "0.0.0.0"
    StrCpy $0 "0"
  ${EndIf}
FunctionEnd

Section
  SetShellVarContext current

  ; A running app keeps its file. Stop before changing anything.
  ${If} ${FileExists} "$INSTDIR\padc-desktop.exe"
    ClearErrors
    Delete "$INSTDIR\padc-desktop.exe"
    ${If} ${Errors}
      MessageBox MB_OK|MB_ICONEXCLAMATION "$(MSG_CLOSE)" /SD IDOK
      Abort
    ${EndIf}
  ${EndIf}

  Call HasWebView2
  ${If} $0 == "0"
    DetailPrint "$(MSG_WEBVIEW)"
    InitPluginsDir
    File "/oname=$PLUGINSDIR\webview2.exe" "${WEBVIEW2_SETUP}"
    ExecWait '"$PLUGINSDIR\webview2.exe" /silent /install'
    Call HasWebView2
    ${If} $0 == "0"
      MessageBox MB_OK|MB_ICONEXCLAMATION "$(MSG_WEBVIEW_FAILED)" /SD IDOK
    ${EndIf}
  ${EndIf}

  SetOutPath "$INSTDIR"
  File "/oname=padc-desktop.exe" "${APP_EXE}"

  ; The app carries the padc command inside and puts it here and in the user's PATH. Doing it from
  ; the app avoids NSIS's string limit, which can truncate a long PATH.
  ExecWait '"$INSTDIR\padc-desktop.exe" --install-cli' $0
  ${If} $0 != "0"
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(MSG_CLI_FAILED)" /SD IDOK
  ${EndIf}

  CreateShortcut "$SMPROGRAMS\padc.lnk" "$INSTDIR\padc-desktop.exe"
  CreateShortcut "$DESKTOP\padc.lnk" "$INSTDIR\padc-desktop.exe"

  WriteUninstaller "$INSTDIR\uninstall.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "padc"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "padc"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\padc-desktop.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" $0
SectionEnd

; Flows and preferences in %USERPROFILE%\.padc belong to the user and are kept.
Section "Uninstall"
  SetShellVarContext current

  ExecWait '"$INSTDIR\padc-desktop.exe" --uninstall-cli'
  ClearErrors
  Delete "$INSTDIR\padc-desktop.exe"
  ${If} ${Errors}
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(MSG_CLOSE)" /SD IDOK
    Abort
  ${EndIf}
  Delete "$INSTDIR\padc-desktop.exe.old.*"
  Delete "$INSTDIR\padc.exe"
  Delete "$INSTDIR\padc.exe.old.*"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  RMDir /r "$APPDATA\padc-desktop.exe" ; WebView2's own data.
  Delete "$SMPROGRAMS\padc.lnk"
  Delete "$DESKTOP\padc.lnk"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd
