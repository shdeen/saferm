; Language strings for messages that the installer script shows. NSIS replaces each variable in a message when it shows
; the message.

; Shown when the uninstaller cannot delete a program, whose file name ProgramToDelete holds.
LangString PROGRAM_REMOVAL_FAILURE ${LANG_ENGLISH} "SafeRM could not remove $ProgramToDelete. If SafeRM is open, close it and run the uninstall again."
