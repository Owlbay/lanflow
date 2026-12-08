; Included by the Windows installer (mygo.json: windows.installerInclude).
;
; The installer finds the folder of an installed copy through its own
; uninstall entry, which is named after the app's identifier. Versions up
; to 0.1.9 used the identifier com.example.lanflow, so an installer of a
; later version would miss a copy of theirs in a folder the user chose
; and install a second one into the default folder. customInit points it
; at that folder instead, unless this version has an entry of its own or
; the folder was given on the command line (/D=).

; Increase solid LZMA dictionary size (default 8 MB) so the three Go binaries
; (Lanflow.exe, mihomo.exe, lanflow-helper.exe) share cross-file compression
; across the solid stream.
SetCompressorDictSize 64

!macro customInit
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.lanflow.app" "InstallLocation"
  StrCmp $0 "" 0 lanflow_init_done
  StrCmp $INSTDIR "$LOCALAPPDATA\Programs\Lanflow" 0 lanflow_init_done
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.example.lanflow" "InstallLocation"
  StrCmp $0 "" lanflow_init_done
  StrCpy $1 $0 1
  StrCmp $1 '"' 0 lanflow_unquote_tail
  StrCpy $0 $0 "" 1
  lanflow_unquote_tail:
  StrCpy $1 $0 1 -1
  StrCmp $1 '"' 0 lanflow_set_instdir
  StrCpy $0 $0 -1
  lanflow_set_instdir:
  StrCmp $0 "" lanflow_init_done
  StrCpy $INSTDIR $0
  lanflow_init_done:
!macroend

!macro customInstall
  ; Apply Windows 10/11 transparent NTFS CompactOS LZX compression to the
  ; installed directory. This shrinks on-disk footprint by ~60-65% without
  ; altering file bytes/SHA-256 or increasing private working-set RAM.
  ; /i ignores errors on non-NTFS volumes (e.g., exFAT/FAT32).
  nsExec::Exec '"$SYSDIR\compact.exe" /c /s:"$INSTDIR" /i /q /exe:lzx'
  Pop $0
!macroend

!macro customUnInstall
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "lanflow.service"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Lanflow"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run" "lanflow.service"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run" "Lanflow"
!macroend
