; MusicNet Desktop Windows 安装包脚本（NSIS 3）
; 默认按当前用户安装到 %LOCALAPPDATA%\Programs\MusicNet，无需管理员权限。
; 安装 Go 核心程序与快捷方式；界面使用系统浏览器/PWA，无需 WebView2 运行时。

Unicode True
ManifestSupportedOS win10
ManifestDPIAware true

!include "MUI2.nsh"
!include "x64.nsh"
!include "WinVer.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"

!define APP_NAME "MusicNet Desktop"
!define APP_EXE "musicnet.exe"
!define APP_VERSION "0.1.105"
!define APP_PUBLISHER "MusicNet"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\MusicNetDesktop"

!define SOURCE_EXE "..\release\MusicNet-Desktop-v0.1.105-windows-amd64\musicnet.exe"
!define SOURCE_YAOD "..\release\MusicNet-Desktop-v0.1.105-windows-amd64\yaod.exe"
!define SOURCE_README "..\README.md"
!define SOURCE_HELP "..\docs\HELP.md"
!define SOURCE_RELEASE_NOTES "..\release\MusicNet-Desktop-v0.1.105-windows-amd64\RELEASE_NOTES.md"
!define APP_ICON "..\assets\icon\icon.ico"

Name "${APP_NAME} ${APP_VERSION}"
OutFile "..\release\MusicNet-Desktop-v${APP_VERSION}-windows-amd64-Setup.exe"
InstallDir "$LOCALAPPDATA\Programs\MusicNet"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
RequestExecutionLevel user
SetCompressor zlib
ShowInstDetails show
ShowUninstDetails show

VIProductVersion "0.1.105.0"
VIAddVersionKey /LANG=2052 "ProductName" "${APP_NAME}"
VIAddVersionKey /LANG=2052 "CompanyName" "${APP_PUBLISHER}"
VIAddVersionKey /LANG=2052 "FileDescription" "${APP_NAME} 安装程序"
VIAddVersionKey /LANG=2052 "FileVersion" "${APP_VERSION}"
VIAddVersionKey /LANG=2052 "ProductVersion" "${APP_VERSION}"
VIAddVersionKey /LANG=2052 "InternalName" "MusicNetSetup"
VIAddVersionKey /LANG=2052 "OriginalFilename" "MusicNet-Desktop-v${APP_VERSION}-windows-amd64-Setup.exe"
VIAddVersionKey /LANG=2052 "LegalCopyright" "MusicNet Desktop"

!define MUI_ICON "${APP_ICON}"
!define MUI_UNICON "${APP_ICON}"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "运行 ${APP_NAME}"
!define MUI_FINISHPAGE_RUN_NOTCHECKED

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "SimpChinese"

Function .onInit
  ; 旧版自动更新可能把 Setup 内容覆盖成安装目录里的 musicnet.exe 并直接运行它。
  ; 这时安装器若继续覆盖自身会报“无法打开要写入的文件”，先复制到临时目录重新启动。
  System::Call 'kernel32::GetModuleFileNameW(i 0, w .r0, i 1024) i .r1'
  ReadRegStr $R1 HKCU "${UNINSTALL_KEY}" "InstallLocation"
  ${If} $R1 == ""
    StrCpy $R1 "$LOCALAPPDATA\Programs\MusicNet"
  ${EndIf}
  StrCpy $R2 "$R1\${APP_EXE}"
  ${If} $R0 == $R2
    System::Call 'kernel32::GetTickCount() i .r2'
    StrCpy $R3 "$TEMP\MusicNetSetupTemp$R2.exe"
    ClearErrors
    CopyFiles /SILENT "$R0" "$R3"
    ${If} ${FileExists} "$R3"
      Exec '"$R3"'
    ${Else}
      MessageBox MB_ICONSTOP|MB_OK "安装程序无法准备临时副本，请关闭正在运行的 MusicNet 后重新运行安装包。"
    ${EndIf}
    Quit
  ${EndIf}

  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP|MB_OK "MusicNet Desktop 仅支持 64 位 Windows 10 / 11。"
    Abort
  ${EndIf}
  ${IfNot} ${AtLeastWin10}
    MessageBox MB_ICONSTOP|MB_OK "MusicNet Desktop 需要 Windows 10 或更高版本。"
    Abort
  ${EndIf}
FunctionEnd

Function EnsureWebView2
  StrCpy $R0 ""
  ReadRegStr $R0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $R0 != ""
  ${AndIf} $R0 != "0.0.0.0"
    DetailPrint "已检测到 Microsoft Edge WebView2 Runtime（$R0），使用原生桌面窗口。"
    Return
  ${EndIf}
  ReadRegStr $R0 HKLM "SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $R0 != ""
  ${AndIf} $R0 != "0.0.0.0"
    DetailPrint "已检测到 Microsoft Edge WebView2 Runtime（$R0），使用原生桌面窗口。"
    Return
  ${EndIf}
  ReadRegStr $R0 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $R0 != ""
  ${AndIf} $R0 != "0.0.0.0"
    DetailPrint "已检测到 Microsoft Edge WebView2 Runtime（$R0），使用原生桌面窗口。"
    Return
  ${EndIf}

  DetailPrint "未检测到 WebView2 Runtime，正在准备在线安装..."
  ; 优先使用同目录/安装目录下随包放置的离线安装器（如果用户自行放入）。
  ${If} ${FileExists} "$EXEDIR\redist\MicrosoftEdgeWebView2RuntimeInstallerX64.exe"
    DetailPrint "检测到随包 WebView2 离线安装器，正在静默安装..."
    nsExec::ExecToLog '"$EXEDIR\redist\MicrosoftEdgeWebView2RuntimeInstallerX64.exe" /silent /install'
    Pop $R1
  ${ElseIf} ${FileExists} "$EXEDIR\MicrosoftEdgeWebView2RuntimeInstallerX64.exe"
    DetailPrint "检测到随包 WebView2 离线安装器，正在静默安装..."
    nsExec::ExecToLog '"$EXEDIR\MicrosoftEdgeWebView2RuntimeInstallerX64.exe" /silent /install'
    Pop $R1
  ${Else}
    StrCpy $R2 "$TEMP\musicnet-webview2-install.ps1"
    ClearErrors
    FileOpen $R3 $R2 w
    ${IfNot} ${Errors}
      FileWrite $R3 "$$ErrorActionPreference = 'Stop'$\r$\n"
      FileWrite $R3 "$$u = 'https://go.microsoft.com/fwlink/p/?LinkId=2124703'$\r$\n"
      FileWrite $R3 "$$f = Join-Path $$env:TEMP 'MicrosoftEdgeWebview2Setup.exe'$\r$\n"
      FileWrite $R3 "Invoke-WebRequest -Uri $$u -OutFile $$f -UseBasicParsing -TimeoutSec 45$\r$\n"
      FileWrite $R3 "Start-Process -FilePath $$f -ArgumentList '/silent','/install' -Wait$\r$\n"
      FileClose $R3
      DetailPrint "正在联网下载并安装 WebView2 Runtime（约 2 MB 引导器，系统安装文件较大）..."
      nsExec::ExecToLog 'powershell.exe -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File "$R2"'
      Pop $R1
      Delete $R2
    ${Else}
      DetailPrint "无法创建 WebView2 在线安装脚本，跳过安装。"
    ${EndIf}
  ${EndIf}

  Sleep 800
  ReadRegStr $R0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $R0 == ""
    ReadRegStr $R0 HKLM "SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${EndIf}
  ${If} $R0 == ""
    ReadRegStr $R0 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${EndIf}
  ${If} $R0 != ""
  ${AndIf} $R0 != "0.0.0.0"
    DetailPrint "WebView2 Runtime 安装完成（$R0）。"
  ${Else}
    DetailPrint "WebView2 Runtime 未安装成功；不影响使用，MusicNet 会自动回退到 Edge/Chrome 独立窗口。"
  ${EndIf}
FunctionEnd

Section "MusicNet Desktop" SecMain
  SectionIn RO
  SetShellVarContext current

  ; 解析静默更新参数：/PID=<旧进程> 时只结束旧实例，避免误杀仍在等待安装完成的更新助手。
  ${GetParameters} $R0
  ${GetOptions} $R0 "/PID=" $R6

  CreateDirectory "$APPDATA\MusicNet\updates"
  FileOpen $R8 "$APPDATA\MusicNet\updates\install.log" a
  ${If} $R8 != ""
    FileSeek $R8 0 END
    FileWrite $R8 "[nsis] start version=${APP_VERSION} INSTDIR=$INSTDIR EXEPATH=$EXEPATH PID=$R6$\r$\n"
    FileClose $R8
  ${EndIf}

  ; 先关闭旧版播放器进程，避免目标 musicnet.exe 被占用导致无法写入。
  ${If} $R6 != ""
    nsExec::Exec 'taskkill /F /PID $R6'
    Pop $2
  ${Else}
    nsExec::Exec 'taskkill /F /IM ${APP_EXE}'
    Pop $0
  ${EndIf}
  Sleep 800

  ; 等旧 exe 的句柄真正释放；删除失败时短暂重试，避免 File 写入报“无法打开要写入的文件”。
  StrCpy $R9 0
  ${Do}
    ClearErrors
    Delete "$INSTDIR\${APP_EXE}"
    ${IfNot} ${Errors}
      ${ExitDo}
    ${EndIf}
    Sleep 500
    IntOp $R9 $R9 + 1
  ${LoopUntil} $R9 >= 12

  SetOutPath "$INSTDIR"
  File /oname=${APP_EXE} "${SOURCE_EXE}"
  File /oname=yaod.exe "${SOURCE_YAOD}"
  File /oname=README.md "${SOURCE_README}"
  File /oname=RELEASE_NOTES.md "${SOURCE_RELEASE_NOTES}"
  SetOutPath "$INSTDIR\docs"
  File /oname=HELP.md "${SOURCE_HELP}"

  WriteUninstaller "$INSTDIR\uninstall.exe"

  ; 安装版没有源码目录下的 release\，把安装包自身放一份到更新发布目录，
  ; 供「自动共享当前版本」找到真正的 Setup 安装包，避免把裸 musicnet.exe 当更新包发出去。
  CreateDirectory "$APPDATA\MusicNet\updates\publish"
  CopyFiles /SILENT "$EXEPATH" "$APPDATA\MusicNet\updates\publish"

  ; 开始菜单与桌面快捷方式
  CreateDirectory "$SMPROGRAMS\MusicNet"
  CreateShortcut "$SMPROGRAMS\MusicNet\MusicNet Desktop.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0
  CreateShortcut "$SMPROGRAMS\MusicNet\卸载 MusicNet Desktop.lnk" "$INSTDIR\uninstall.exe"
  CreateShortcut "$DESKTOP\MusicNet Desktop.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0

  ; 卸载信息（当前用户）
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "${APP_PUBLISHER}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" $0

  ; App Paths，支持 Win+R 直接运行 musicnet
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\App Paths\${APP_EXE}" "" "$INSTDIR\${APP_EXE}"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\App Paths\${APP_EXE}" "Path" "$INSTDIR"

  ; 按需检测 WebView2：已有则跳过，缺少时联网安装 Evergreen 运行时；失败则由程序回退到浏览器独立窗口。
  Call EnsureWebView2

  FileOpen $R8 "$APPDATA\MusicNet\updates\install.log" a
  ${If} $R8 != ""
    FileSeek $R8 0 END
    FileWrite $R8 "[nsis] done version=${APP_VERSION}$\r$\n"
    FileClose $R8
  ${EndIf}

  ; 静默安装且不是由新版更新助手调度（无 /PID）时，安装完直接拉起新版本。
  ; 兼容旧版更新脚本：即使它后续重启逻辑失败，安装器本身也已完成重启。
  ${If} $R6 == ""
    IfSilent 0 +2
    Exec '"$INSTDIR\${APP_EXE}"'
  ${EndIf}
SectionEnd

Function un.onInit
  SetShellVarContext current
FunctionEnd

Section "Uninstall"
  SetShellVarContext current

  Delete "$DESKTOP\MusicNet Desktop.lnk"
  Delete "$SMPROGRAMS\MusicNet\MusicNet Desktop.lnk"
  Delete "$SMPROGRAMS\MusicNet\卸载 MusicNet Desktop.lnk"
  RMDir "$SMPROGRAMS\MusicNet"

  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\yaod.exe"
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\RELEASE_NOTES.md"
  Delete "$INSTDIR\docs\HELP.md"
  RMDir "$INSTDIR\docs"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"

  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\App Paths\${APP_EXE}"

  ; 默认保留 %APPDATA%\MusicNet 下的用户曲库、列表、缓存和 P2P 数据，
  ; 避免卸载时误删用户自己的音乐缓存；如需彻底清理可手动删除该目录。
SectionEnd
