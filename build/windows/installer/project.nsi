Unicode true

!define PRODUCT_EXECUTABLE "VlessVPN.exe"
!include "wails_tools.nsh"

VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion "${INFO_PRODUCTVERSION}.0"
VIAddVersionKey "CompanyName" "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion" "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion" "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright" "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName" "${INFO_PRODUCTNAME}"
ManifestDPIAware true

!include "MUI.nsh"
!include "LogicLib.nsh"
!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\${PRODUCT_EXECUTABLE}"
!define MUI_FINISHPAGE_RUN_TEXT "Launch Vless VPN"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "..\..\..\LICENSES\GPL-3.0.txt"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "Russian"

Name "${INFO_PRODUCTNAME}"
OutFile "..\..\bin\VlessVPN-Setup-x64.exe"
InstallDir "$PROGRAMFILES64\${INFO_COMPANYNAME}\${INFO_PRODUCTNAME}"
RequestExecutionLevel admin
ShowInstDetails show
ShowUninstDetails show

Function .onInit
  !insertmacro wails.checkArchitecture
FunctionEnd

Section "Vless VPN" SEC_MAIN
  SetShellVarContext all
  !insertmacro wails.webview2runtime
  IfFileExists "$INSTDIR\${PRODUCT_EXECUTABLE}" 0 old_service_removed
  ExecWait '"$INSTDIR\${PRODUCT_EXECUTABLE}" --uninstall-service'
old_service_removed:
  SetOutPath "$INSTDIR"
  !insertmacro wails.files
  File /oname=THIRD_PARTY_NOTICES.md "..\..\..\LICENSES\THIRD_PARTY_NOTICES.md"
  File /oname=GPL-3.0.txt "..\..\..\LICENSES\GPL-3.0.txt"
  File /oname=sing-box-LICENSE.txt "..\..\..\LICENSES\sing-box-LICENSE.txt"
  File /oname=wintun-LICENSE.txt "..\..\..\LICENSES\wintun-LICENSE.txt"

  CreateDirectory "$SMPROGRAMS\Vless VPN"
  CreateShortcut "$SMPROGRAMS\Vless VPN\Vless VPN.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  CreateShortcut "$DESKTOP\Vless VPN.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  !insertmacro wails.writeUninstaller
SectionEnd

Section "uninstall"
  SetShellVarContext all
  nsExec::ExecToLog '"$INSTDIR\${PRODUCT_EXECUTABLE}" --cleanup'
  ExecWait '"$INSTDIR\${PRODUCT_EXECUTABLE}" --uninstall-service'
  Delete "$SMPROGRAMS\Vless VPN\Vless VPN.lnk"
  RMDir "$SMPROGRAMS\Vless VPN"
  Delete "$DESKTOP\Vless VPN.lnk"
  RMDir /r "$INSTDIR"
  RMDir "$PROGRAMFILES64\${INFO_COMPANYNAME}"
  !insertmacro wails.deleteUninstaller
SectionEnd
