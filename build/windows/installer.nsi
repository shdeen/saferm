Unicode True
RequestExecutionLevel user
Name "SafeRM"
!ifndef PRODUCT_VERSION
  !define PRODUCT_VERSION "0.1.0"
!endif
!define PUBLISHER "Shulem Deen"
VIProductVersion "${PRODUCT_VERSION}.0"
VIAddVersionKey /LANG=1033 "ProductName" "SafeRM"
VIAddVersionKey /LANG=1033 "CompanyName" "${PUBLISHER}"
VIAddVersionKey /LANG=1033 "FileDescription" "SafeRM installer"
VIAddVersionKey /LANG=1033 "ProductVersion" "${PRODUCT_VERSION}"
VIAddVersionKey /LANG=1033 "FileVersion" "${PRODUCT_VERSION}"
VIAddVersionKey /LANG=1033 "LegalCopyright" "${PUBLISHER}"
OutFile "${BUILD_DIR}\saferm-app-windows-${TARGET_ARCH}-setup.exe"
InstallDir "$LOCALAPPDATA\Programs\SafeRM"
InstallDirRegKey HKCU "Software\SafeRM" "InstallDirectory"
; A signed release defines SIGNED_PLUGIN_DIR as a folder that holds signed copies of the plug-ins that setup and the
; uninstaller extract. The compiler then takes those plug-ins from that folder.
!ifdef SIGNED_PLUGIN_DIR
  !addplugindir /x86-unicode "${SIGNED_PLUGIN_DIR}"
!endif
; A signed release defines UNINSTALLER_SIGNING_COMMAND as a command that signs the file named by its last argument.
; The compiler then stops unless that command signs the uninstaller and exits with status 0.
!ifdef UNINSTALLER_SIGNING_COMMAND
  !uninstfinalize '${UNINSTALLER_SIGNING_COMMAND} "%1"' = 0
!endif
!include "MUI2.nsh"
!include "LogicLib.nsh"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

; Notification registrations of SafeRM Notify. The notification library registers its default activator class, below
; the current user's classes, only when no other program has.
!define APP_REGISTRATION "Software\Classes\AppUserModelId\SafeRM"
!define CLASSES "Software\Classes\CLSID"
!define DEFAULT_ACTIVATOR "{0F82E845-CB89-4039-BDBF-67CA33254C76}"

; Install the desktop app, notifier, and CLI for the current user. Register the
; uninstaller and shortcut, update PATH, and restart the notifier if it was running.
Section "SafeRM"
  SetShellVarContext current
  StrCpy $1 2
  ClearErrors
  IfFileExists "$INSTDIR\saferm-notify.exe" 0 +2
    ExecWait '"$INSTDIR\saferm-notify.exe" --quit' $1
  ${If} ${Errors}
    StrCpy $1 -1
  ${EndIf}
  ${If} $1 != 0
  ${AndIf} $1 != 2
    MessageBox MB_ICONSTOP "SafeRM Notify could not be stopped. Close it before continuing the installation." /SD IDOK
    SetErrorLevel 1
    Abort
  ${EndIf}
  SetOutPath "$INSTDIR"
  File "${BUILD_DIR}\saferm-app.exe"
  File "${BUILD_DIR}\saferm-notify.exe"
  File "${BUILD_DIR}\saferm.exe"
  File "path.ps1"
  SetRegView 64
  WriteRegStr HKCU "Software\SafeRM" "InstallDirectory" "$INSTDIR"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\SafeRM.lnk" "$INSTDIR\saferm-app.exe"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\SafeRM" "DisplayName" "SafeRM"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\SafeRM" "Publisher" "${PUBLISHER}"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\SafeRM" "DisplayVersion" "${PRODUCT_VERSION}"
  WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\SafeRM" "Language" 1033
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\SafeRM" "UninstallString" '$\"$INSTDIR\Uninstall.exe$\"'
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\SafeRM" "DisplayIcon" "$INSTDIR\saferm-app.exe"
  WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\SafeRM" "NoModify" 1
  WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\SafeRM" "NoRepair" 1
  ClearErrors
  ExecWait '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$INSTDIR\path.ps1" Add "$INSTDIR"' $0
  ${If} ${Errors}
  ${OrIf} $0 != 0
    SetErrorLevel 1
    Abort
  ${EndIf}
  SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "STR:Environment" /TIMEOUT=5000
  ${If} $1 == 0
    ClearErrors
    Exec '"$INSTDIR\saferm-notify.exe"'
    ${If} ${Errors}
      MessageBox MB_ICONEXCLAMATION "SafeRM was installed, but SafeRM Notify could not be restarted." /SD IDOK
    ${EndIf}
  ${EndIf}
SectionEnd

; How many times the uninstaller tries to delete a program, and how long it waits between tries. Windows can hold a
; program's file for a moment after the program first runs. On ARM64 Windows, the x64 emulation cache holds SafeRM
; Notify's file after the uninstaller's quit request.
!define DELETE_ATTEMPTS 20
!define DELETE_INTERVAL_MILLISECONDS 250
; The number of the current attempt to delete a program, and the file name of the program.
Var DeleteAttempt
Var ProgramToDelete
!include "messages.nsh"

; Delete the named program from the installation directory. When the program exists and still cannot be deleted after
; every attempt, as while it runs, report it and stop the uninstall with error level 1.
!macro DeleteProgram PROGRAM
  StrCpy $DeleteAttempt 1
  StrCpy $ProgramToDelete "${PROGRAM}"
  ClearErrors
  Delete "$INSTDIR\${PROGRAM}"
  ${While} ${Errors}
    ${If} $DeleteAttempt >= ${DELETE_ATTEMPTS}
      MessageBox MB_ICONSTOP "$(PROGRAM_REMOVAL_FAILURE)" /SD IDOK
      SetErrorLevel 1
      Abort
    ${EndIf}
    Sleep ${DELETE_INTERVAL_MILLISECONDS}
    IntOp $DeleteAttempt $DeleteAttempt + 1
    ClearErrors
    Delete "$INSTDIR\${PROGRAM}"
  ${EndWhile}
!macroend

; Stop the notifier and wait for it to exit, then delete the installed programs. When a program cannot be deleted, stop
; with the Installed apps entry and the uninstaller in place, so that the uninstall can run again. Otherwise remove the
; PATH directory, the notification registrations and icon where they point to this installation, the registry settings,
; the shortcut, the notification setup marker, and the rest of the installation directory.
Section "Uninstall"
  SetShellVarContext current
  SetRegView 64
  StrCpy $1 2
  ClearErrors
  ; A --quit request waits for the running SafeRM Notify to exit. It exits with 0 once SafeRM Notify has exited and with
  ; 2 when none was running.
  IfFileExists "$INSTDIR\saferm-notify.exe" 0 +2
    ExecWait '"$INSTDIR\saferm-notify.exe" --quit' $1
  ${If} ${Errors}
    StrCpy $1 -1
  ${EndIf}
  ${If} $1 != 0
  ${AndIf} $1 != 2
    MessageBox MB_ICONSTOP "SafeRM Notify could not be stopped. Close it before continuing the uninstall." /SD IDOK
    SetErrorLevel 1
    Abort
  ${EndIf}
  ; Windows deletes no program while it runs. The desktop app is the program most likely to be running, and SafeRM Notify
  ; goes last, so that another attempt still finds it to stop.
  !insertmacro DeleteProgram "saferm-app.exe"
  !insertmacro DeleteProgram "saferm.exe"
  !insertmacro DeleteProgram "saferm-notify.exe"
  ClearErrors
  ExecWait '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$INSTDIR\path.ps1" Remove "$INSTDIR"' $0
  ${If} ${Errors}
  ${OrIf} $0 != 0
    SetErrorLevel 1
    Abort
  ${EndIf}
  SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "STR:Environment" /TIMEOUT=5000
  ; SafeRM Notify registers its activator class by the GUID in CustomActivator, with the command '"<notifier>" %1',
  ; and names its notification icon after the same GUID.
  ReadRegStr $2 HKCU "${APP_REGISTRATION}" "CustomActivator"
  ${If} $2 != ""
    ReadRegStr $3 HKCU "${CLASSES}\$2\LocalServer32" ""
    ${If} $3 == '"$INSTDIR\saferm-notify.exe" %1'
      DeleteRegKey HKCU "${CLASSES}\$2"
      DeleteRegKey HKCU "${APP_REGISTRATION}"
      Delete "$TEMP\SafeRM$2.png"
    ${EndIf}
  ${EndIf}
  ; The notification library registers its default activator class with the notifier's path as the whole command.
  ReadRegStr $3 HKCU "${CLASSES}\${DEFAULT_ACTIVATOR}\LocalServer32" ""
  ${If} $3 == "$INSTDIR\saferm-notify.exe"
    DeleteRegKey HKCU "${CLASSES}\${DEFAULT_ACTIVATOR}"
  ${EndIf}
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "com.shdeen.saferm.notify"
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\SafeRM"
  DeleteRegKey HKCU "Software\SafeRM"
  Delete "$SMPROGRAMS\SafeRM.lnk"
  Delete "$PROFILE\.saferm\notifications.setup"
  Delete "$INSTDIR\path.ps1"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
