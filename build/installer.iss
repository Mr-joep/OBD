; The installer, made with Inno Setup 7:
;   iscc /DVersion=0.1.0 /DExe=C:\path\CANMonitor.exe /DOut=C:\path build\installer.iss
; It installs for one user, so nobody needs an administrator password, and the
; app can update itself.
#ifndef Version
  #error Use /DVersion=0.1.0
#endif
#ifndef Exe
  #define Exe "..\CANMonitor.exe"
#endif
#ifndef Out
  #define Out "."
#endif
; Another name and ID only for testing, next to the real one.
#ifndef Name
  #define Name "CAN Monitor"
#endif
#ifndef Id
  #define Id "7E1B5C0A-52D3-4B0E-9C1F-0BD2C4A9D7E5"
#endif
#ifndef ExeName
  #define ExeName "CANMonitor.exe"
#endif

[Setup]
AppId={{{#Id}}
AppName={#Name}
AppVersion={#Version}
AppVerName={#Name} {#Version}
AppPublisher=CAN Monitor
AppPublisherURL=https://obd.mr-joep.nl
AppSupportURL=https://obd.mr-joep.nl/manual
VersionInfoVersion={#Version}
DefaultDirName={autopf}\{#Name}
DisableProgramGroupPage=yes
DisableDirPage=auto
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
LicenseFile=..\LICENSE.md
SetupIconFile=icon.ico
UninstallDisplayIcon={app}\{#ExeName}
UninstallDisplayName={#Name}
OutputDir={#Out}
OutputBaseFilename=CANMonitor-Setup
WizardStyle=modern
Compression=lzma2/max
SolidCompression=yes
CloseApplications=force
RestartApplications=no

[Languages]
Name: "en"; MessagesFile: "compiler:Default.isl"
Name: "nl"; MessagesFile: "compiler:Languages\Dutch.isl"

[CustomMessages]
en.RemoveData=Do you also want to remove your settings, your Garage and your login from this PC?%n%nRecordings in your Documents folder always stay.
nl.RemoveData=Wil je ook je instellingen, je Garage en je login van deze pc verwijderen?%n%nOpnames in je map Documenten blijven altijd staan.

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"

[Files]
Source: "{#Exe}"; DestDir: "{app}"; DestName: "{#ExeName}"; Flags: ignoreversion
Source: "..\LICENSE.md"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\{#Name}"; Filename: "{app}\{#ExeName}"
Name: "{autodesktop}\{#Name}"; Filename: "{app}\{#ExeName}"; Tasks: desktopicon

[Run]
Filename: "{app}\{#ExeName}"; Description: "{cm:LaunchProgram,{#Name}}"; Flags: nowait postinstall skipifsilent
; After an update by the app itself.
Filename: "{app}\{#ExeName}"; Flags: nowait; Check: Relaunch

[Code]
function Relaunch: Boolean;
begin
  Result := WizardSilent and (ExpandConstant('{param:relaunch|0}') = '1');
end;

procedure CurUninstallStepChanged(Step: TUninstallStep);
begin
  if (Step = usPostUninstall) and not UninstallSilent then
    if MsgBox(ExpandConstant('{cm:RemoveData}'), mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES then
    begin
      DelTree(ExpandConstant('{userappdata}\{#Name}'), True, True, True);
      DelTree(ExpandConstant('{userappdata}\{#ExeName}'), True, True, True);
      DelTree(ExpandConstant('{localappdata}\{#Name}'), True, True, True);
    end;
end;
