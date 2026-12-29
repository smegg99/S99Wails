# s99app/files/nsis/project.nsi
# The app's installer; scripts/windows.sh first copies MicrosoftEdgeWebview2Setup.exe and the license texts here.
# Usage: makensis -DINFO_...=<value> -DARG_WAILS_AMD64_BINARY=<app.exe> -DARG_OUTFILE=<installer.exe> project.nsi
Unicode true

!include "wails_tools.nsh"

!ifndef ARG_OUTFILE
    !error "Pass the installer path with -DARG_OUTFILE=<path>"
!endif

# Windows version resources have four parts.
VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"

VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

ManifestDPIAware true

!include "MUI.nsh"

!define MUI_ICON "../icon.ico"
!define MUI_UNICON "../icon.ico"
!define MUI_FINISHPAGE_NOAUTOCLOSE
!define MUI_ABORTWARNING

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

Name "${INFO_PRODUCTNAME}"
OutFile "${ARG_OUTFILE}"
!if "${WAILS_INSTALL_SCOPE}" == "user"
    InstallDir "$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}"
!else
    InstallDir "$PROGRAMFILES64\${INFO_COMPANYNAME}\${INFO_PRODUCTNAME}"
!endif
ShowInstDetails show

Function .onInit
    !insertmacro wails.checkArchitecture
FunctionEnd

Section
    # Without a build time inside, the same program gives the same installer.
    SetDateSave off

    !insertmacro wails.setShellContext

    !insertmacro wails.webview2runtime

    SetOutPath $INSTDIR

    !insertmacro wails.files
    File "LICENSE.txt"
    File "THIRD_PARTY_NOTICES.txt"

    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    CreateShortCut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"

    !insertmacro wails.associateFiles
    !insertmacro wails.associateCustomProtocols

    !insertmacro wails.writeUninstaller

    SetRegView 64
    !if "${WAILS_INSTALL_SCOPE}" == "user"
        WriteRegStr HKCU "${UNINST_KEY}" "URLInfoAbout" "${INFO_HOMEPAGE}"
    !else
        WriteRegStr HKLM "${UNINST_KEY}" "URLInfoAbout" "${INFO_HOMEPAGE}"
    !endif
SectionEnd

Section "uninstall"
    !insertmacro wails.setShellContext

    # Only what this installer wrote. The app's settings, data and WebView2 files in the user profile stay.
    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
    Delete "$INSTDIR\LICENSE.txt"
    Delete "$INSTDIR\THIRD_PARTY_NOTICES.txt"

    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"

    !insertmacro wails.unassociateFiles
    !insertmacro wails.unassociateCustomProtocols

    # The app's notification keys, under the name in Wails' application.Options, and its session keys. HKCU is the hive
    # of the account that approved the uninstall.
    SetRegView 64
    ReadRegStr $0 HKCU "Software\Classes\AppUserModelId\${INFO_PRODUCTNAME}" "CustomActivator"
    # An empty CustomActivator skips the next line: "CLSID\" alone would delete every class this user registered.
    StrCmp $0 "" +2
    DeleteRegKey HKCU "Software\Classes\CLSID\$0"
    # Every go-toast app shares this class, so it is deleted only while it names this program.
    ReadRegStr $1 HKCU "Software\Classes\CLSID\{0F82E845-CB89-4039-BDBF-67CA33254C76}\LocalServer32" ""
    StrCmp $1 "$INSTDIR\${PRODUCT_EXECUTABLE}" 0 +2
    DeleteRegKey HKCU "Software\Classes\CLSID\{0F82E845-CB89-4039-BDBF-67CA33254C76}"
    DeleteRegKey HKCU "Software\Classes\AppUserModelId\${INFO_PRODUCTNAME}"
    DeleteRegKey HKCU "Software\${INFO_PRODUCTNAME}\NotificationCategories"
    DeleteRegKey /ifempty HKCU "Software\${INFO_PRODUCTNAME}"
    # Session keys of runtimestore: <program>-runtime, or one per profile, <program>-<profile>-runtime. After a delete
    # the next key has the same index.
    StrLen $5 "${INFO_PROJECTNAME}-"
    StrCpy $2 0
    sessions:
        EnumRegKey $1 HKCU "Software" $2
        StrCmp $1 "" sessions_done
        StrCpy $3 $1 $5
        StrCpy $4 $1 "" -8
        StrCmp "$3|$4" "${INFO_PROJECTNAME}-|-runtime" 0 +3
        DeleteRegKey HKCU "Software\$1"
        Goto sessions
        IntOp $2 $2 + 1
        Goto sessions
    sessions_done:

    !insertmacro wails.deleteUninstaller
    # Not recursive: a folder holding files this installer did not write is kept.
    RMDir "$INSTDIR"
SectionEnd
