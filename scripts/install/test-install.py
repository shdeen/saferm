#!/usr/bin/env python3
"""Permanent native installer checks using actual packaged SafeRM applications.

Invariants tested (permanent): downloaded packages install all three executables;
the CLI runs and is reachable by name; reinstall preserves user data; invalid
checksums and unavailable downloads leave the installation unchanged; APT can
read a download even when the invoking user's home is private. Only the two
GitHub URLs in the installer copy are redirected to the local HTTP server.
On Windows, PowerShell 5.1 and 7 must return after setup restarts a running notifier
and report a native failure with its exit code. Linux and Windows tests require disposable runners.

With `--webview2 absent`, `--webview2 user`, or `--webview2 machine`, run the WebView2 Runtime
checks instead, on a disposable Windows desktop that has no connected network adapter, has no
SafeRM installed, and registers the runtime nowhere or in that one place. The release's installer
runs alone with `/S`, starts no runtime installer, and installs a CLI that reports the release's
version. With the runtime registered, SafeRM then opens its window, answers No when SafeRM Notify's
question appears, shows no other native message, and restores a deleted file from its Operations
page. Without it, SafeRM offers Microsoft's download
in a native message before any window: Cancel and closing the message deliver nothing, and OK
delivers the exact download address to the user's browser for https addresses. That browser must
receive each address as an argument of a process that the launch starts, as Microsoft Edge does.
These checks rely on a Windows VM, because GitHub's hosted runners, as the workflow runs them,
provide no such machine. `remove-webview2-runtime.ps1`, beside this script, removes the runtime
for the machine or the user.

With `--installed-release`, run the installed release checks instead, on Windows, for an account
without SafeRM, a setup marker, a SafeRM configuration file, a Run value for SafeRM Notify,
go-toast's default notification class, or a running SafeRM Notify. `--signatures verify` also
checks the signatures of setup and the installed programs, and `--signatures skip` leaves them
unchecked; one of the two is required. The release's installer runs directly with `/S`, each
installation in its own folder of the work directory. The checks cover setup's version resource,
the Installed apps entry, the Start menu shortcut, PATH, `saferm version`, and the uninstall
command that Installed apps records. `--desktop` adds the checks that need the account's desktop
and the WebView2 Runtime, with no SafeRM running: the refusal through the Start menu shortcut, the
uninstall while SafeRM runs, the uninstall after Yes and a notification, and the restore after
reinstall. `--earlier-candidate-dir` and `--earlier-candidate-version` add to them an upgrade over
the refusal from an installer of a lower version. `--previous-release-dir` and `--previous-version`
add the upgrade from the previous release.

With `--notify-consent`, run the packaged consent checks instead, against the supplied installed
`saferm-app.exe`, on the desktop of a disposable standard account that has the WebView2 Runtime
registered, no Run value for SafeRM Notify, and neither SafeRM nor SafeRM Notify running. SafeRM
and the CLI get a temporary home directory. `--development-app` adds a development build.

With `--uninstaller-signing-failure`, compile the installer instead from `saferm-app.exe`,
`saferm-notify.exe`, and `saferm.exe` in the supplied directory, with an uninstaller signing
command that fails. NSIS 3.08 or newer must run as `makensis`.
"""
import argparse
import ctypes
from ctypes import wintypes
import functools
import hashlib
import http.server
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import tomllib
import uuid

# Checkout that holds SafeRM's message catalog, the labels of the SafeRM window, the Windows installer
# script, and the document that the restore check deletes.
REPOSITORY = Path(__file__).resolve().parents[2]
# Registry path of the Evergreen WebView2 Runtime's registration, below SOFTWARE for the machine
# and below Software for the user.
RUNTIME_REGISTRATION = r'Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}'
# Class name of a native Windows message window.
MESSAGE_WINDOW_CLASS = '#32770'
# The image file names of Microsoft Edge, the WebView2 Runtime, Edge Update, and their installers
# begin with one of these.
RUNTIME_PROGRAM_PREFIXES = ('microsoftedge', 'msedge')
# Address of Microsoft's Evergreen Bootstrapper, which OK must deliver to the default browser.
BOOTSTRAPPER_ADDRESS = 'https://go.microsoft.com/fwlink/p/?LinkId=2124703'
# Window messages and the button IDs of a native message with OK and Cancel or with Yes and No.
# - WM_CLOSE closes the message; WM_COMMAND presses the button whose ID it carries.
# - DM_GETDEFID asks for the default button; DC_HASDEFID marks an answer that names one.
WM_CLOSE, WM_COMMAND, DM_GETDEFID, DC_HASDEFID = 0x0010, 0x0111, 0x0400, 0x534B
IDOK, IDCANCEL, IDYES, IDNO = 1, 2, 6, 7
# Control ID of a native message's text.
MESSAGE_TEXT = 0xFFFF
# Arguments of AssocQueryStringW. ASSOCF_IS_PROTOCOL reads the program that the user has chosen
# for a protocol such as https, and ASSOCSTR_EXECUTABLE asks for that program's file.
PROTOCOL_ASSOCIATION, ASSOCIATED_PROGRAM = 0x1000, 2
# PowerShell functions that find the SafeRM window and its controls through UI Automation. Find-Window
# finds the window of the process named by SAFERM_TEST_APP_PID by the title in SAFERM_TEST_APP_NAME,
# passing over windows of the class in SAFERM_TEST_MESSAGE_CLASS. Find-Named finds a control by its
# label and type. Each waits up to a minute.
WINDOW_AUTOMATION_FUNCTIONS = r"""$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$element = [System.Windows.Automation.AutomationElement]
$scope = [System.Windows.Automation.TreeScope]
$controlType = [System.Windows.Automation.ControlType]
function New-Condition($property, $value) { New-Object System.Windows.Automation.PropertyCondition($property, $value) }
function Find-Control($parent, $searchScope, [System.Windows.Automation.Condition[]]$conditions, $description) {
    $condition = New-Object System.Windows.Automation.AndCondition -ArgumentList (, $conditions)
    $deadline = (Get-Date).AddSeconds(60)
    while ((Get-Date) -lt $deadline) {
        $control = $parent.FindFirst($searchScope, $condition)
        if ($control) { return $control }
        Start-Sleep -Milliseconds 200
    }
    throw "SafeRM did not show $description"
}
function Find-Named($parent, $name, $type) {
    Find-Control $parent ($scope::Descendants) @((New-Condition $element::NameProperty $name), (New-Condition $element::ControlTypeProperty $type)) "'$name'"
}
function Find-Window {
    $messageClass = New-Condition $element::ClassNameProperty $env:SAFERM_TEST_MESSAGE_CLASS
    Find-Control ($element::RootElement) ($scope::Children) @(
        (New-Condition $element::ProcessIdProperty ([int]$env:SAFERM_TEST_APP_PID)),
        (New-Condition $element::NameProperty $env:SAFERM_TEST_APP_NAME),
        (New-Object System.Windows.Automation.NotCondition($messageClass))) 'its window'
}
"""
# PowerShell that restores the one restorable operation through the SafeRM window, finding the
# operation's restore control and the confirmation by the labels in SAFERM_TEST_RESTORE and
# SAFERM_TEST_RESTORE_TITLE.
WINDOW_RESTORE_SCRIPT = WINDOW_AUTOMATION_FUNCTIONS + r"""try {
    $window = Find-Window
    (Find-Named $window $env:SAFERM_TEST_RESTORE ($controlType::Button)).GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
    $confirmation = Find-Named $window $env:SAFERM_TEST_RESTORE_TITLE ($controlType::Window)
    (Find-Named $confirmation $env:SAFERM_TEST_RESTORE ($controlType::Button)).GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}"""
# Registry paths below HKEY_CURRENT_USER that the cases read and change.
# - RUN_KEY holds the commands that Windows starts at sign-in, and RUN_VALUE is SafeRM Notify's value.
# - STARTUP_APPROVED_KEY records whether Startup apps has turned each Run value on or off, under the Run
#   value's name.
# - INSTALLED_APPS_KEY is SafeRM's entry in Installed apps, and UNINSTALL_KEY holds every such entry.
# - PRODUCT_KEY records SafeRM's installation directory.
# - APP_REGISTRATIONS_KEY holds notification registrations, each named by its app's name, and
#   CLASSES_KEY holds COM classes.
# - UNRELATED_CLASS_SERVER is the server key of a class that belongs to no SafeRM installation.
# - USER_ENVIRONMENT_KEY holds the user's PATH, which MACHINE_ENVIRONMENT_KEY, below HKEY_LOCAL_MACHINE,
#   precedes for the machine.
RUN_KEY = r'Software\Microsoft\Windows\CurrentVersion\Run'
RUN_VALUE = 'com.shdeen.saferm.notify'
STARTUP_APPROVED_KEY = r'Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run'
INSTALLED_APPS_KEY = r'Software\Microsoft\Windows\CurrentVersion\Uninstall\SafeRM'
UNINSTALL_KEY = r'Software\Microsoft\Windows\CurrentVersion\Uninstall'
PRODUCT_KEY = r'Software\SafeRM'
APP_REGISTRATIONS_KEY = r'Software\Classes\AppUserModelId'
CLASSES_KEY = r'Software\Classes\CLSID'
UNRELATED_CLASS_SERVER = CLASSES_KEY + r'\{2EA5F4BF-967F-4579-8C8D-C3E91C922F62}\LocalServer32'
USER_ENVIRONMENT_KEY = 'Environment'
MACHINE_ENVIRONMENT_KEY = r'SYSTEM\CurrentControlSet\Control\Session Manager\Environment'
# A FILETIME counts 100-nanosecond intervals since 1601-01-01. This is the count at 1970-01-01.
FILETIME_UNIX_OFFSET = 116444736000000000
# Class that go-toast registers as its notification activator when it finds the class unregistered, and
# the class's server key below HKEY_CURRENT_USER.
TOAST_CLASS = '{0F82E845-CB89-4039-BDBF-67CA33254C76}'
TOAST_CLASS_SERVER = CLASSES_KEY + '\\' + TOAST_CLASS + r'\LocalServer32'
# File names of the installed programs.
APPLICATION_NAME, NOTIFIER_NAME, CLI_NAME, UNINSTALLER_NAME = 'saferm-app.exe', 'saferm-notify.exe', 'saferm.exe', 'Uninstall.exe'
# Names of the installation directory, which contains a space, and of an unrelated user PATH directory,
# both in the work directory of one installation.
INSTALL_DIRECTORY_NAME, UNRELATED_DIRECTORY_NAME = 'Safe RM Programs', 'Unrelated Tools'
# SafeRM's data directory in this account, its configuration file, a file that every uninstall must
# leave in it, and the file where SafeRM Notify publishes its listener's endpoint.
DATA_DIR = Path.home() / '.saferm'
CONFIGURATION_FILE = DATA_DIR / 'config.toml'
PRESERVATION_FILE = DATA_DIR / 'release-check-preservation'
NOTIFICATION_ENDPOINT_FILE = DATA_DIR / 'notifications.json'
# Product fields of setup and Installed apps, and the signer of the release's signatures.
PRODUCT_NAME, PUBLISHER, LANGUAGE, SIGNER = 'SafeRM', 'Shulem Deen', 1033, 'Shalom Deen'
# Contents of the setup marker after No.
REFUSAL = 'declined'
# Review rule that holds every delete of a file whose name ends in .review for approval.
REVIEW_RULE = '*.review'
# Seconds that a case waits for an effect that must not happen, at most for one that must, at most for
# setup or the uninstaller, and between two readings of a condition.
SETTLE_SECONDS, EFFECT_SECONDS, SETUP_SECONDS, POLL_SECONDS = 5, 60, 600, 0.1
# SafeRM's Go message catalog and the frontend's labels.
CATALOG = tomllib.loads((REPOSITORY / 'internal' / 'appstrings' / 'app-strings.toml').read_text(encoding='utf-8'))
LABELS = json.loads((REPOSITORY / 'frontend' / 'src' / 'shared' / 'appstrings.json').read_text(encoding='utf-8'))
# PowerShell that finds an Approve and a Deny button in the SafeRM window, by the labels in
# SAFERM_TEST_APPROVE and SAFERM_TEST_DENY.
PENDING_ROW_SCRIPT = WINDOW_AUTOMATION_FUNCTIONS + r"""try {
    $window = Find-Window
    Find-Named $window $env:SAFERM_TEST_APPROVE ($controlType::Button) | Out-Null
    Find-Named $window $env:SAFERM_TEST_DENY ($controlType::Button) | Out-Null
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}"""
# PowerShell that prints the content of each notification that Windows keeps in its notification history
# for the app named by SAFERM_TEST_APP_ID.
NOTIFICATION_HISTORY_SCRIPT = r"""$null = [Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime]
foreach ($notification in [Windows.UI.Notifications.ToastNotificationManager]::History.GetHistory($env:SAFERM_TEST_APP_ID)) {
    $notification.Content.GetXml()
}"""


def checksum(path):
    """Read the file at the supplied path and return its hexadecimal SHA-256 digest."""
    return hashlib.sha256(path.read_bytes()).hexdigest()


def run_installer(installer_script, environment, system, output_path, timeout=None):
    """Run the installer for the specified system and return the completed process.

    Use the supplied environment. Write combined standard output and standard error
    to the supplied log path and print the same text.
    """
    if system == 'windows':
        command_text = """$ErrorActionPreference = 'Stop'
try {
    irm $env:SAFERM_TEST_INSTALLER_URL | iex
    $installedCli = Join-Path $env:SAFERM_INSTALL_DIR 'saferm.exe'
    if ((Get-Command saferm -CommandType Application).Source -ne $installedCli) {
        throw "PowerShell did not resolve saferm to $installedCli"
    }
    saferm help | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "saferm help exited with $LASTEXITCODE" }
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}"""
        installer_command = [environment.get('SAFERM_TEST_POWERSHELL', 'pwsh'), '-NoProfile', '-NonInteractive', '-Command', command_text]
        # A background notifier may inherit stdout. Waiting for pipe EOF would test the notifier's lifetime again.
        with output_path.open('wb') as installer_log:
            installer_result = subprocess.run(installer_command, env=environment, stdout=installer_log,
                                              stderr=subprocess.STDOUT, timeout=timeout)
        installer_result.stdout = output_path.read_text(errors='replace')
        remaining_downloads = list(Path(environment['TEMP']).glob('saferm-install-*'))
        assert not remaining_downloads, f'Installer left temporary downloads: {remaining_downloads}'
    else:
        # A pipe is the public invocation: package-manager prompts must not consume script input.
        installer_result = subprocess.run(['sh'], input=installer_script.read_text(), env=environment, text=True,
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        output_path.write_text(installer_result.stdout)
    print(installer_result.stdout, flush=True)
    return installer_result


def verify_installation(system, environment, version, installer_output):
    """Check the installed executables, CLI lookup, and platform-specific version metadata against the
    requested release. Run CLI help and return the executable checksums by path."""
    if system == 'darwin':
        application_bundle = Path(environment['SAFERM_INSTALL_DIR']) / 'SafeRM.app'
        cli_path = application_bundle / 'Contents/MacOS/saferm'
        executables = [cli_path, application_bundle / 'Contents/MacOS/saferm-app', application_bundle / 'Contents/Library/LoginItems/SafeRM Notify.app/Contents/MacOS/saferm-notify']
        assert (Path(environment['SAFERM_BIN_DIR']) / 'saferm').resolve() == cli_path.resolve()
        subprocess.run(['codesign', '--verify', '--deep', '--strict', str(application_bundle)], check=True)
        import plistlib
        with (application_bundle / 'Contents/Info.plist').open('rb') as plist_file:
            assert plistlib.load(plist_file)['CFBundleShortVersionString'] == version
        with (application_bundle / 'Contents/Library/LoginItems/SafeRM Notify.app/Contents/Info.plist').open('rb') as plist_file:
            assert plistlib.load(plist_file)['CFBundleShortVersionString'] == version
    elif system == 'windows':
        install_dir = Path(environment['SAFERM_INSTALL_DIR'])
        cli_path = install_dir / CLI_NAME
        executables = [install_dir / name for name in [CLI_NAME, APPLICATION_NAME, NOTIFIER_NAME, UNINSTALLER_NAME]]
        assert read_value(INSTALLED_APPS_KEY, 'DisplayVersion') == version
        user_path = read_value(USER_ENVIRONMENT_KEY, 'Path')
        assert [directory.lower().rstrip('\\') for directory in user_path.split(';')].count(str(install_dir).lower().rstrip('\\')) == 1
    else:
        cli_path = Path('/usr/bin/saferm')
        executables = [Path('/usr/lib/saferm') / name for name in ['saferm', 'saferm-app', 'saferm-notify']]
        assert cli_path.resolve() == Path('/usr/lib/saferm/saferm')
        if shutil.which('dpkg-query'):
            installed_version = subprocess.check_output(['dpkg-query', '-W', '-f=${Version}', 'saferm-app'], text=True)
        else:
            installed_version = subprocess.check_output(['rpm', '-q', '--qf', '%{VERSION}', 'saferm-app'], text=True)
        assert installed_version == version, installed_version
        for executable in executables[1:]:
            library_report = subprocess.check_output(['ldd', str(executable)], text=True, stderr=subprocess.STDOUT)
            assert 'not found' not in library_report, library_report
    for executable in executables:
        assert executable.is_file(), executable
    subprocess.run([str(cli_path), 'help'], env=environment, check=True, stdout=subprocess.DEVNULL)
    if system != 'windows':
        shell_cli = shutil.which('saferm', path=environment['PATH'])
        installed_cli = Path(environment.get('SAFERM_BIN_DIR', '/usr/bin')) / 'saferm'
        assert shell_cli and installed_cli.samefile(shell_cli), (shell_cli, installed_cli)
        shadow_warning = json.loads(Path(__file__).with_name('copy.json').read_text())['shell']['shadowed_path']
        assert (shadow_warning % (shell_cli, installed_cli)) not in installer_output, installer_output
    return {str(executable): checksum(executable) for executable in executables}


def notifier_window_pid():
    """Return the PID that accepts SafeRM Notify shutdown requests in this Windows session, or zero."""
    user32 = ctypes.windll.user32
    find_window = user32.FindWindowExW
    find_window.argtypes = [wintypes.HWND, wintypes.HWND, wintypes.LPCWSTR, wintypes.LPCWSTR]
    find_window.restype = wintypes.HWND
    notifier_window = find_window(-3, None, 'wails-app-com.shdeen.saferm.notify-sic', 'wails-app-com.shdeen.saferm.notify-siw')
    notifier_pid = wintypes.DWORD()
    if notifier_window:
        user32.GetWindowThreadProcessId(wintypes.HWND(notifier_window), ctypes.byref(notifier_pid))
    return notifier_pid.value


def wait_for_notifier(required_notifier_pid=None):
    """Return the PID of a ready notifier, optionally requiring a particular instance."""
    deadline = time.monotonic() + 20
    while time.monotonic() < deadline:
        notifier_pid = notifier_window_pid()
        if notifier_pid and (required_notifier_pid is None or notifier_pid == required_notifier_pid):
            return notifier_pid
        time.sleep(0.1)
    raise AssertionError(f'SafeRM Notify did not become ready (requested PID: {required_notifier_pid})')


def check_windows_completion(installer_script, environment, version, work_dir):
    """Permanent: a running notifier survives reinstall and a native failure reports its exit code."""
    installer_messages = json.loads(Path(__file__).with_name('copy.json').read_text())['powershell']
    notifier_path = Path(environment['SAFERM_INSTALL_DIR']) / NOTIFIER_NAME
    assert not notifier_window_pid(), 'Fresh installation unexpectedly started SafeRM Notify'
    damaged_install_directory = work_dir / 'Damaged SafeRM'
    damaged_install_directory.mkdir()
    # NSIS returns 1 when it cannot execute the installed notifier to request shutdown.
    (damaged_install_directory / NOTIFIER_NAME).write_bytes(b'Invalid Windows executable')
    for powershell in ('pwsh', 'powershell'):
        shell_environment = dict(environment, SAFERM_TEST_POWERSHELL=powershell)
        original_notifier = subprocess.Popen([notifier_path], env=shell_environment)
        try:
            wait_for_notifier(original_notifier.pid)
            reinstall_result = run_installer(installer_script, shell_environment, 'windows',
                                             work_dir / f'notify-{powershell}.log', timeout=120)
            assert reinstall_result.returncode == 0, reinstall_result.stdout
            assert installer_messages['installed'].format(version) in reinstall_result.stdout, reinstall_result.stdout
            assert original_notifier.poll() is not None, 'Setup left the original notifier running'
            # The new helper may still be registering its window when the installer returns.
            assert wait_for_notifier() != original_notifier.pid
        finally:
            notifier_shutdown = subprocess.run([notifier_path, '--quit'], env=shell_environment, timeout=20)
            assert notifier_shutdown.returncode in (0, 2), f'SafeRM Notify shutdown exited with {notifier_shutdown.returncode}'
        failure_environment = dict(shell_environment, SAFERM_INSTALL_DIR=str(damaged_install_directory))
        failure_result = run_installer(installer_script, failure_environment, 'windows',
                                       work_dir / f'native-failure-{powershell}.log', timeout=120)
        assert failure_result.returncode != 0, failure_result.stdout
        assert installer_messages['install_failed'].format(1) in failure_result.stdout, failure_result.stdout
        assert installer_messages['installed'].format(version) not in failure_result.stdout, failure_result.stdout
        print(f'PASS {powershell} returns after notifier restart and reports native installer failure', flush=True)


def run_uninstaller(install_dir, environment):
    """Run the installed Windows uninstaller without its window and require its success."""
    # _?= prevents the NSIS uninstaller from detaching; wait for actual completion.
    uninstaller_result = subprocess.run(f'"{install_dir / UNINSTALLER_NAME}" /S _?={install_dir}', env=environment)
    assert uninstaller_result.returncode == 0, 'Uninstall failed'


@functools.cache
def load_windows():
    """Return kernel32, ntdll, user32, and shell32 with the result and argument types of the functions
    that these checks call."""
    kernel32, ntdll, user32, shell32 = (ctypes.WinDLL(library_name, use_last_error=True) for library_name in ['kernel32', 'ntdll', 'user32', 'shell32'])
    handle, pointer, number, window = wintypes.HANDLE, ctypes.c_void_p, wintypes.DWORD, wintypes.HWND
    for library, function_name, result_type, *argument_types in [
            (kernel32, 'CreateJobObjectW', handle, pointer, wintypes.LPCWSTR),
            (kernel32, 'CreateIoCompletionPort', handle, handle, handle, pointer, number),
            (kernel32, 'SetInformationJobObject', wintypes.BOOL, handle, ctypes.c_int, pointer, number),
            (kernel32, 'QueryInformationJobObject', wintypes.BOOL, handle, ctypes.c_int, pointer, number, pointer),
            (kernel32, 'AssignProcessToJobObject', wintypes.BOOL, handle, handle),
            (kernel32, 'GetQueuedCompletionStatus', wintypes.BOOL, handle, pointer, pointer, pointer, number),
            (kernel32, 'PostQueuedCompletionStatus', wintypes.BOOL, handle, number, pointer, pointer),
            (kernel32, 'TerminateJobObject', wintypes.BOOL, handle, wintypes.UINT),
            (kernel32, 'OpenProcess', handle, number, wintypes.BOOL, number),
            (kernel32, 'QueryFullProcessImageNameW', wintypes.BOOL, handle, number, wintypes.LPWSTR, pointer),
            (kernel32, 'CloseHandle', wintypes.BOOL, handle),
            (kernel32, 'LocalFree', pointer, pointer),
            (kernel32, 'K32EnumProcesses', wintypes.BOOL, ctypes.POINTER(number), number, ctypes.POINTER(number)),
            (kernel32, 'GetExitCodeProcess', wintypes.BOOL, handle, ctypes.POINTER(number)),
            (kernel32, 'TerminateProcess', wintypes.BOOL, handle, wintypes.UINT),
            (kernel32, 'ProcessIdToSessionId', wintypes.BOOL, number, ctypes.POINTER(number)),
            (kernel32, 'GetCurrentThreadId', number),
            (ntdll, 'NtResumeProcess', wintypes.LONG, handle),
            (ntdll, 'NtQueryInformationProcess', wintypes.LONG, handle, ctypes.c_int, pointer, wintypes.ULONG, pointer),
            (user32, 'FindWindowExW', window, window, window, wintypes.LPCWSTR, wintypes.LPCWSTR),
            (user32, 'GetWindowThreadProcessId', number, window, pointer),
            (user32, 'IsWindowVisible', wintypes.BOOL, window),
            (user32, 'GetClassNameW', ctypes.c_int, window, wintypes.LPWSTR, ctypes.c_int),
            (user32, 'GetDlgItem', window, window, ctypes.c_int),
            (user32, 'GetDlgItemTextW', wintypes.UINT, window, ctypes.c_int, wintypes.LPWSTR, ctypes.c_int),
            (user32, 'SendMessageW', ctypes.c_ssize_t, window, wintypes.UINT, wintypes.WPARAM, wintypes.LPARAM),
            (user32, 'PostMessageW', wintypes.BOOL, window, wintypes.UINT, wintypes.WPARAM, wintypes.LPARAM),
            (user32, 'GetProcessWindowStation', handle),
            (user32, 'GetThreadDesktop', handle, number),
            (user32, 'OpenInputDesktop', handle, number, wintypes.BOOL, number),
            (user32, 'CloseDesktop', wintypes.BOOL, handle),
            (user32, 'GetUserObjectInformationW', wintypes.BOOL, handle, ctypes.c_int, pointer, number, pointer),
            (user32, 'GetWindow', window, window, wintypes.UINT),
            (user32, 'GetWindowTextW', ctypes.c_int, window, wintypes.LPWSTR, ctypes.c_int),
            (shell32, 'CommandLineToArgvW', ctypes.POINTER(wintypes.LPWSTR), wintypes.LPCWSTR, ctypes.POINTER(ctypes.c_int)),
            (shell32, 'IsUserAnAdmin', wintypes.BOOL)]:
        library_function = getattr(library, function_name)
        library_function.restype, library_function.argtypes = result_type, argument_types
    return kernel32, ntdll, user32, shell32


class ProcessTree:
    """Run one Windows program inside a job and record every process that the job ever holds."""

    def __init__(self, command, environment):
        """Start the command suspended, place it in a new job that reports each new process to a
        recording thread, and let it run."""
        self.kernel32, self.ntdll, _, _ = load_windows()
        self.job = self.kernel32.CreateJobObjectW(None, None)
        self.port = self.kernel32.CreateIoCompletionPort(wintypes.HANDLE(-1), None, None, 1)
        # JOBOBJECT_ASSOCIATE_COMPLETION_PORT holds a completion key and the port. 7 selects that structure.
        port_association = (ctypes.c_void_p * 2)(None, self.port)
        assert self.kernel32.SetInformationJobObject(self.job, 7, port_association, ctypes.sizeof(port_association)), ctypes.WinError(ctypes.get_last_error())
        # Image file names of the recorded processes in lowercase, and their handles in the same order.
        self.image_names = []
        self.process_handles = []
        # Count of the processes that the job itself reports having held, known once the job is closed.
        self.process_total = None
        self.recorder = threading.Thread(target=self.record, daemon=True)
        self.recorder.start()
        # 0x4 is CREATE_SUSPENDED: the program runs only after it has joined the job.
        self.root = subprocess.Popen(command, env=environment, creationflags=0x4)
        # 0x1FFFFF is PROCESS_ALL_ACCESS.
        root_handle = self.kernel32.OpenProcess(0x1FFFFF, False, self.root.pid)
        assert self.kernel32.AssignProcessToJobObject(self.job, root_handle), ctypes.WinError(ctypes.get_last_error())
        self.ntdll.NtResumeProcess(root_handle)
        self.kernel32.CloseHandle(root_handle)

    def record(self):
        """Record the handle and image file name of each process that joins the job, until the port
        receives the closing message."""
        message, completion_key, process_id = wintypes.DWORD(), ctypes.c_void_p(), ctypes.c_void_p()
        # 0xFFFFFFFF waits without a limit. The closing message has the number zero.
        while self.kernel32.GetQueuedCompletionStatus(self.port, ctypes.byref(message), ctypes.byref(completion_key),
                                                       ctypes.byref(process_id), 0xFFFFFFFF) and message.value:
            # 6 is JOB_OBJECT_MSG_NEW_PROCESS. 0x1000 is PROCESS_QUERY_LIMITED_INFORMATION.
            if message.value == 6:
                process_handle = self.kernel32.OpenProcess(0x1000, False, process_id.value)
                image_path = ctypes.create_unicode_buffer(32768)
                self.kernel32.QueryFullProcessImageNameW(process_handle, 0, image_path, ctypes.byref(wintypes.DWORD(len(image_path))))
                self.process_handles.append(process_handle)
                self.image_names.append(Path(image_path.value).name.lower())

    def close(self, seconds=0):
        """Wait up to the given seconds for the program to exit, end every process left in the job,
        and stop recording. Return the program's exit status, or None when it had to be ended."""
        try:
            exit_status = self.root.wait(seconds)
        except subprocess.TimeoutExpired:
            exit_status = None
        self.kernel32.TerminateJobObject(self.job, 1)
        self.root.wait()
        self.kernel32.PostQueuedCompletionStatus(self.port, 0, None, None)
        self.recorder.join()
        # 1 selects JOBOBJECT_BASIC_ACCOUNTING_INFORMATION: four 64-bit times, then four 32-bit counts,
        # of which the second is the total of processes that the job has held.
        accounting = (wintypes.DWORD * 12)()
        assert self.kernel32.QueryInformationJobObject(self.job, 1, accounting, ctypes.sizeof(accounting), None), ctypes.WinError(ctypes.get_last_error())
        self.process_total = accounting[9]
        for open_handle in [self.job, self.port] + [process_handle for process_handle in self.process_handles if process_handle]:
            self.kernel32.CloseHandle(open_handle)
        return exit_status

    def list_images(self):
        """Return the image file name of every process that the closed job held. Stop when the job
        held a process that was not recorded or could not be identified, because new-process
        messages can be lost."""
        assert self.process_total == len(self.image_names) and all(self.image_names), \
            f'The job held {self.process_total} processes, of which these were recorded: {self.image_names}'
        return self.image_names


def list_top_windows(process_id):
    """Return the handle of each top-level window of the process on this desktop, visible or not."""
    _, _, user32, _ = load_windows()
    process_windows = []
    window = None
    while window := user32.FindWindowExW(None, window, None, None):
        owner_id = wintypes.DWORD()
        user32.GetWindowThreadProcessId(window, ctypes.byref(owner_id))
        if owner_id.value == process_id:
            process_windows.append(window)
    return process_windows


def read_class_name(window):
    """Return the class name of the window."""
    _, _, user32, _ = load_windows()
    class_name = ctypes.create_unicode_buffer(256)
    user32.GetClassNameW(window, class_name, len(class_name))
    return class_name.value


def list_windows(process_id):
    """Return the handle and class name of each visible top-level window of the process."""
    _, _, user32, _ = load_windows()
    return [(window, read_class_name(window)) for window in list_top_windows(process_id) if user32.IsWindowVisible(window)]


def read_object_name(user_object):
    """Return the name of the window station or desktop with the supplied handle."""
    _, _, user32, _ = load_windows()
    object_name = ctypes.create_unicode_buffer(256)
    # 2 is UOI_NAME.
    user32.GetUserObjectInformationW(user_object, 2, object_name, ctypes.sizeof(object_name), None)
    return object_name.value


def describe_desktop(process_id, setup_log_file):
    """Return a report for a failed desktop case: this account and whether it runs elevated, the
    sessions of this process and of the supplied one, the window station and desktop of this process
    and the desktop that receives input, every top-level window of the supplied process, its child
    processes, and the contents of the supplied setup log file, when one is supplied."""
    kernel32, _, user32, shell32 = load_windows()
    session_ids = []
    for reported_id in [os.getpid(), process_id]:
        session_id = wintypes.DWORD()
        session_ids.append(session_id.value if kernel32.ProcessIdToSessionId(reported_id, ctypes.byref(session_id)) else None)
    # 0x1 is DESKTOP_READOBJECTS. Without access to the desktop that receives input, its name stays unknown.
    input_desktop = user32.OpenInputDesktop(0, False, 0x1)
    input_desktop_name = read_object_name(input_desktop) if input_desktop else None
    if input_desktop:
        user32.CloseDesktop(input_desktop)
    report = [f"account {os.environ.get('USERNAME')}, elevated: {bool(shell32.IsUserAnAdmin())}",
              f'sessions: this process {session_ids[0]}, process {process_id} {session_ids[1]}',
              f'window station {read_object_name(user32.GetProcessWindowStation())}, '
              f'desktop {read_object_name(user32.GetThreadDesktop(kernel32.GetCurrentThreadId()))}, input desktop {input_desktop_name}']
    for window in list_top_windows(process_id):
        # 4 is GW_OWNER.
        report.append(f'window {window:#x}: class {read_class_name(window)!r}, title {read_window_title(window)!r}, '
                      f'visible: {bool(user32.IsWindowVisible(window))}, owner {user32.GetWindow(window, 4) or 0:#x}')
    # A diagnostic that fails is reported in its place, so that the report never replaces the failure it explains.
    try:
        child_query = subprocess.run(['powershell', '-NoProfile', '-NonInteractive', '-Command',
                                      "Get-CimInstance Win32_Process -Filter ('ParentProcessId = ' + $env:SAFERM_TEST_PARENT) | ForEach-Object { '{0} {1}' -f $_.ProcessId, $_.Name }"],
                                     env=dict(os.environ, SAFERM_TEST_PARENT=str(process_id)), capture_output=True, text=True, errors='replace', timeout=120)
        if child_query.returncode:
            report.append(f'child processes: the query exited with {child_query.returncode}: {child_query.stderr.strip()}')
        else:
            child_processes = [child_line.strip() for child_line in child_query.stdout.splitlines() if child_line.strip()]
            report.append('child processes: ' + ('; '.join(child_processes) or 'none'))
    except (OSError, subprocess.TimeoutExpired) as query_error:
        report.append(f'child processes: the query failed: {query_error}')
    if setup_log_file:
        try:
            setup_text = setup_log_file.read_text(encoding='utf-8', errors='replace').strip() if setup_log_file.is_file() else 'absent'
        except OSError as read_error:
            setup_text = f'unreadable: {read_error}'
        report.append(f'{setup_log_file}: {setup_text}')
    return '\n'.join(report)


def read_runtime_state():
    """Return where a WebView2 Runtime version above 0.0.0.0 is registered: 'machine', 'user',
    'machine and user', or 'absent'."""
    import winreg
    registered_locations = []
    # The machine's registration is in the 32-bit registry view on 64-bit Windows.
    for location, root_key, software_key, registry_view in [('machine', winreg.HKEY_LOCAL_MACHINE, 'SOFTWARE', winreg.KEY_WOW64_32KEY),
                                                            ('user', winreg.HKEY_CURRENT_USER, 'Software', 0)]:
        try:
            with winreg.OpenKey(root_key, software_key + '\\' + RUNTIME_REGISTRATION, 0, winreg.KEY_QUERY_VALUE | registry_view) as registry_key:
                runtime_version, value_type = winreg.QueryValueEx(registry_key, 'pv')
        except FileNotFoundError:
            continue
        if value_type == winreg.REG_SZ and re.fullmatch(r'[0-9]+(\.[0-9]+){3}', runtime_version) and re.search('[1-9]', runtime_version):
            registered_locations.append(location)
    return ' and '.join(registered_locations) or 'absent'


def require_desktop():
    """Stop unless this process runs on an interactive Windows desktop, where it finds an ordinary native
    Yes/No message of another process and closes it with No."""
    _, _, user32, _ = load_windows()
    # Processes that can show windows to the user run in the window station WinSta0.
    assert read_object_name(user32.GetProcessWindowStation()) == 'WinSta0', 'These checks need an interactive desktop'
    # 4 is MB_YESNO. MessageBoxW returns the ID of the button that closed the message.
    message_process = subprocess.Popen([sys.executable, '-I', '-c',
                                        "import ctypes, sys; sys.exit(ctypes.windll.user32.MessageBoxW(None, 'Desktop check', 'Desktop check', 4))"])
    try:
        deadline = time.monotonic() + EFFECT_SECONDS
        while not (messages := read_messages(message_process.pid)):
            assert time.monotonic() < deadline, 'This desktop shows no native message of another process\n' + describe_desktop(message_process.pid, None)
            time.sleep(POLL_SECONDS)
        answer(messages[0], IDNO)
        try:
            pressed_button = message_process.wait(EFFECT_SECONDS)
        except subprocess.TimeoutExpired:
            pressed_button = None
        assert pressed_button == IDNO, f'Answering No closed the native message of another process with {pressed_button}'
    finally:
        if message_process.poll() is None:
            message_process.kill()


def require_runtime_machine(runtime_state):
    """Stop unless this is an interactive Windows desktop with no connected network adapter, without
    an installed SafeRM, and with the WebView2 Runtime registered exactly as declared."""
    assert platform.system() == 'Windows', 'The WebView2 Runtime checks need Windows'
    require_desktop()
    # -ErrorAction Stop makes a failed adapter query exit nonzero instead of printing nothing.
    adapter_query = subprocess.run(['powershell', '-NoProfile', '-NonInteractive', '-Command', "(Get-NetAdapter -ErrorAction Stop | Where-Object Status -eq 'Up').Name"],
                                   capture_output=True, text=True, timeout=120)
    assert adapter_query.returncode == 0, f'The network adapters could not be listed: {adapter_query.stderr}'
    connected_adapters = [adapter_name for adapter_name in adapter_query.stdout.splitlines() if adapter_name.strip()]
    assert not connected_adapters, f'The WebView2 Runtime checks need a machine without a network connection; connected: {connected_adapters}'
    assert read_runtime_state() == runtime_state, f'The WebView2 Runtime is registered for: {read_runtime_state()}'
    assert not key_exists(INSTALLED_APPS_KEY), 'Refusing to replace an existing SafeRM installation'


def install_silently(release_dir, version, runtime_state):
    """Permanent: the release's Windows installer, run alone with /S, exits 0 without showing a window,
    starts no WebView2 Runtime or Edge Update installer, leaves the runtime's registration as it was,
    and installs a CLI that reports the release's version. Return the installation directory."""
    setup = ProcessTree([str(find_setup(release_dir, version)), '/S'], os.environ.copy())
    try:
        deadline = time.monotonic() + 300
        while setup.root.poll() is None:
            assert not list_windows(setup.root.pid), 'Silent setup showed a window'
            assert time.monotonic() < deadline, 'Silent setup did not finish'
            time.sleep(0.05)
    finally:
        exit_status = setup.close()
    assert exit_status == 0, f'Silent setup exited with {exit_status} after starting {setup.image_names}'
    install_dir = Path(read_value(PRODUCT_KEY, 'InstallDirectory'))
    try:
        runtime_programs = [image_name for image_name in setup.list_images() if image_name.startswith(RUNTIME_PROGRAM_PREFIXES)]
        assert not runtime_programs, f'Silent setup started {runtime_programs}'
        assert read_runtime_state() == runtime_state, f'Setup changed the WebView2 Runtime registration to: {read_runtime_state()}'
        printed_version = json.loads(subprocess.check_output([install_dir / CLI_NAME, 'version', '--json']))
        assert printed_version == {'version': version}, printed_version
    except BaseException:
        # Setup succeeded, so a later run would refuse this installation unless it is removed here.
        run_uninstaller(install_dir, os.environ.copy())
        raise
    return install_dir


def check_installed_runtime(release_dir, version, work_dir, runtime_state):
    """Permanent: with the WebView2 Runtime registered for the machine alone or for the user alone and
    no network connection, silent setup succeeds and SafeRM opens its window. SafeRM Notify's question,
    when SafeRM shows it, is answered No, and SafeRM shows no other native message. A file deleted
    through the installed CLI is restored from that window's Operations page."""
    require_runtime_machine(runtime_state)
    install_dir = install_silently(release_dir, version, runtime_state)
    try:
        test_home = work_dir / 'home'
        test_home.mkdir()
        environment = dict(os.environ, USERPROFILE=str(test_home))
        document = work_dir / 'restorable document.md'
        document_contents = (REPOSITORY / 'README.md').read_bytes()
        document.write_bytes(document_contents)
        subprocess.run([install_dir / CLI_NAME, 'delete', '--json', document, 'Checking the SafeRM window'], env=environment, check=True, stdout=subprocess.DEVNULL)
        assert not document.exists(), 'The installed CLI did not delete the file'
        application = ProcessTree([str(install_dir / APPLICATION_NAME)], environment)
        try:
            dismiss_notifier_question(application, test_home)
            window_environment = dict(environment, SAFERM_TEST_APP_PID=str(application.root.pid), SAFERM_TEST_APP_NAME=LABELS['appName'],
                                      SAFERM_TEST_MESSAGE_CLASS=MESSAGE_WINDOW_CLASS, SAFERM_TEST_RESTORE=LABELS['restore'],
                                      SAFERM_TEST_RESTORE_TITLE=LABELS['restoreTitle'])
            restore_result = subprocess.run(['powershell', '-NoProfile', '-NonInteractive', '-Command', WINDOW_RESTORE_SCRIPT],
                                            env=window_environment, text=True, capture_output=True, timeout=300)
            assert restore_result.returncode == 0, restore_result.stdout + restore_result.stderr
            deadline = time.monotonic() + 30
            restored_contents = None
            while restored_contents is None:
                assert time.monotonic() < deadline, 'The SafeRM window did not restore the deleted file'
                try:
                    restored_contents = document.read_bytes()
                except (FileNotFoundError, PermissionError):
                    # The file is absent until the restore, and Windows can refuse a read for a moment after it reappears.
                    time.sleep(0.1)
            assert restored_contents == document_contents, 'The restored file differs from the deleted one'
            window_classes = [class_name for _, class_name in list_windows(application.root.pid)]
            assert window_classes and MESSAGE_WINDOW_CLASS not in window_classes, f'SafeRM showed these windows: {window_classes}'
        finally:
            application.close()
    finally:
        run_uninstaller(install_dir, os.environ.copy())
    print(f'PASS WebView2 Runtime registered for the {runtime_state}: silent setup offline, and a restore from the SafeRM window', flush=True)


def dismiss_notifier_question(application, home):
    """Wait until SafeRM has recorded its SafeRM Notify setup under the supplied home directory.
    Answer No to SafeRM Notify's question when SafeRM shows it, and stop on any other native message.
    When no setup is recorded in time, the failure includes the desktop report with SafeRM's setup
    log."""
    deadline = time.monotonic() + 60
    while not setup_marker(home).exists():
        for message in read_messages(application.root.pid):
            message_text = read_message_text(message)
            assert message_text == CATALOG['dialog']['notifyConsent'], f'SafeRM showed a native message: {message_text}'
            answer(message, IDNO)
        assert time.monotonic() < deadline, 'SafeRM recorded no SafeRM Notify setup\n' + describe_desktop(application.root.pid, setup_log(home))
        time.sleep(0.05)


def read_browser():
    """Return the lowercase image file name of the program that the user has chosen for https
    addresses."""
    query_association = ctypes.WinDLL('shlwapi').AssocQueryStringW
    query_association.restype = ctypes.c_long
    query_association.argtypes = [wintypes.DWORD, ctypes.c_int, wintypes.LPCWSTR, wintypes.LPCWSTR, wintypes.LPWSTR, ctypes.POINTER(wintypes.DWORD)]
    browser_path = ctypes.create_unicode_buffer(32768)
    query_status = query_association(PROTOCOL_ASSOCIATION, ASSOCIATED_PROGRAM, 'https', None, browser_path, ctypes.byref(wintypes.DWORD(len(browser_path))))
    assert query_status == 0 and browser_path.value, f'Windows names no program for https addresses: {query_status:#x}'
    return Path(browser_path.value).name.lower()


def open_offer(install_dir):
    """Permanent: SafeRM launched without the WebView2 Runtime shows one native message before any
    other window. The message carries the catalog's download offer with OK and Cancel, and Cancel
    is its default button. Return the launch and that message."""
    _, _, user32, _ = load_windows()
    application = ProcessTree([str(install_dir / APPLICATION_NAME)], os.environ.copy())
    try:
        deadline = time.monotonic() + 30
        while not (application_windows := list_windows(application.root.pid)):
            assert application.root.poll() is None, f'SafeRM offered no download and exited with status {application.root.returncode}'
            assert time.monotonic() < deadline, 'SafeRM showed no window'
            time.sleep(0.05)
        assert [class_name for _, class_name in application_windows] == [MESSAGE_WINDOW_CLASS], application_windows
        offer = application_windows[0][0]
        offer_text = read_message_text(offer)
        assert offer_text == CATALOG['dialog']['webViewOffer'], offer_text
        assert user32.GetDlgItem(offer, IDOK) and user32.GetDlgItem(offer, IDCANCEL), 'The offer lacks OK or Cancel'
        assert read_default_button(offer) == IDCANCEL, f"The offer's default button is {read_default_button(offer)}"
    except BaseException:
        application.close()
        raise
    return application, offer


def read_arguments(application):
    """Return the image file name and the arguments of each process of the launch that is still
    running."""
    _, _, _, shell32 = load_windows()
    process_arguments = []
    for image_name, process_handle in zip(list(application.image_names), list(application.process_handles)):
        # 60 is ProcessCommandLineInformation. It fills the buffer with a UNICODE_STRING, whose
        # byte length comes first and whose character pointer follows at pointer alignment.
        command_line = ctypes.create_string_buffer(70000)
        if process_handle and application.ntdll.NtQueryInformationProcess(process_handle, 60, command_line, len(command_line), None) == 0:
            byte_length = wintypes.USHORT.from_buffer(command_line).value
            characters = ctypes.c_void_p.from_buffer(command_line, ctypes.sizeof(ctypes.c_void_p)).value
            argument_count = ctypes.c_int()
            arguments = shell32.CommandLineToArgvW(ctypes.wstring_at(characters, byte_length // 2), ctypes.byref(argument_count))
            process_arguments.append((image_name, [arguments[position] for position in range(1, argument_count.value)]))
            application.kernel32.LocalFree(arguments)
    return process_arguments


def read_notifier_setup():
    """Return the current user's Run value for SafeRM Notify, or None, and whether the setup marker
    exists in the user's home directory."""
    return read_value(RUN_KEY, RUN_VALUE), setup_marker(Path.home()).exists()


def declined_offer(install_dir, version):
    """Permanent: Cancel, and closing the message, each end the launch with status 0, deliver no
    address to a browser, and start no runtime installer. The launch ends before SafeRM Notify's
    setup: it starts no SafeRM Notify and leaves the Run value and the setup marker as they were. The
    installed CLI still runs, and the next launch shows the offer again."""
    _, _, user32, _ = load_windows()
    browser = read_browser()
    for answer_name, message, button in [('Cancel', WM_COMMAND, IDCANCEL), ('closing the message', WM_CLOSE, 0)]:
        notifier_setup = read_notifier_setup()
        application, offer = open_offer(install_dir)
        user32.PostMessageW(offer, message, button, 0)
        exit_status = application.close(30)
        assert exit_status == 0, f'{answer_name}: SafeRM exited with status {exit_status}'
        opened_programs = [image_name for image_name in application.list_images()
                           if image_name in (browser, NOTIFIER_NAME) or image_name.startswith(RUNTIME_PROGRAM_PREFIXES)]
        assert not opened_programs, f'{answer_name}: SafeRM started {opened_programs}'
        assert read_notifier_setup() == notifier_setup, f'{answer_name}: SafeRM changed its SafeRM Notify setup to {read_notifier_setup()}'
        printed_version = json.loads(subprocess.check_output([install_dir / CLI_NAME, 'version', '--json']))
        assert printed_version == {'version': version}, printed_version
    print('PASS WebView2 Runtime absent: the offer precedes any window; Cancel and closing it end the launch before SafeRM Notify setup, and the next launch offers again', flush=True)


def accepted_offer(install_dir):
    """Permanent: OK delivers the exact address of Microsoft's bootstrapper to the user's browser for
    https addresses and ends the launch with status 0. With the runtime still absent, the next launch
    shows the offer again."""
    _, _, user32, _ = load_windows()
    browser = read_browser()
    application, offer = open_offer(install_dir)
    try:
        user32.PostMessageW(offer, WM_COMMAND, IDOK, 0)
        deadline = time.monotonic() + 30
        while not any(image_name == browser and BOOTSTRAPPER_ADDRESS in arguments for image_name, arguments in read_arguments(application)):
            assert time.monotonic() < deadline, f'{browser} did not receive the address; SafeRM started {read_arguments(application)}'
            time.sleep(0.02)
    finally:
        exit_status = application.close(30)
    assert exit_status == 0, f'SafeRM exited with status {exit_status}'
    assert read_runtime_state() == 'absent', read_runtime_state()
    application, offer = open_offer(install_dir)
    user32.PostMessageW(offer, WM_COMMAND, IDCANCEL, 0)
    assert application.close(30) == 0
    print('PASS WebView2 Runtime absent: OK delivers the bootstrapper address to the browser, and the next launch offers again', flush=True)


def check_absent_runtime(release_dir, version):
    """Permanent: without the WebView2 Runtime and without a network connection, silent setup
    installs SafeRM and starts no runtime installer; the desktop app then offers the download."""
    require_runtime_machine('absent')
    install_dir = install_silently(release_dir, version, 'absent')
    print('PASS WebView2 Runtime absent: silent setup offline installs the CLI and starts no runtime installer', flush=True)
    try:
        declined_offer(install_dir, version)
        accepted_offer(install_dir)
    finally:
        run_uninstaller(install_dir, os.environ.copy())


def run_cases(release_dir, version, work_dir, previous_release_dir=None, previous_version=None):
    """Check installation, reinstallation, and failure cases on the host.

    - Serve the supplied releases over local HTTP and save installer logs in the work directory.
    - Install the previous version first when a previous release is supplied.
    - On Windows, run the uninstaller and check that it preserves the user's test data.
    """
    system = platform.system().lower()
    server_dir = work_dir / 'server'
    download_dir = server_dir / 'download' / ('v' + version)
    download_dir.mkdir(parents=True)
    for release_file in release_dir.iterdir():
        if release_file.is_file():
            shutil.copy2(release_file, download_dir / release_file.name)
    if previous_release_dir:
        previous_download_dir = server_dir / 'download' / ('v' + previous_version)
        previous_download_dir.mkdir()
        for release_file in previous_release_dir.iterdir():
            if release_file.is_file():
                shutil.copy2(release_file, previous_download_dir / release_file.name)
    (server_dir / 'latest.json').write_text(json.dumps({'tag_name': 'v' + version}))
    request_handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=str(server_dir))
    http_server = http.server.ThreadingHTTPServer(('127.0.0.1', 0), request_handler)
    server_thread = threading.Thread(target=http_server.serve_forever, daemon=True)
    server_thread.start()
    server_url = f'http://127.0.0.1:{http_server.server_port}'
    installer_script = server_dir / 'install.ps1' if system == 'windows' else work_dir / 'install.sh'
    installer_script.write_text((Path(__file__).parent / installer_script.name).read_text().replace(
        'https://api.github.com/repos/shdeen/saferm/releases/latest', server_url + '/latest.json').replace(
        'https://github.com/shdeen/saferm/releases', server_url))
    environment = os.environ.copy()
    for name in ['SAFERM_VERSION', 'SAFERM_INSTALL_DIR', 'SAFERM_BIN_DIR']:
        environment.pop(name, None)
    isolated_home = work_dir / 'home'
    isolated_home.mkdir(mode=0o700)
    data_home = Path(os.environ['USERPROFILE']) if system == 'windows' else isolated_home
    preservation_file = data_home / '.saferm' / 'installer-preservation-check'
    preservation_file.parent.mkdir(exist_ok=True)
    assert not preservation_file.exists(), 'Refusing to overwrite an existing test marker'
    preservation_file.write_text('Existing SafeRM data must survive installation.')
    environment['HOME'] = str(isolated_home)
    environment['TMPDIR'] = str(isolated_home)  # A private temp parent must not cause APT's warning.
    if system == 'darwin':
        applications = work_dir / 'Applications'
        binaries = work_dir / 'bin'
        applications.mkdir()
        binaries.mkdir()
        # Exercise shells that find the installed CLI through a directory symlink, as on Fedora.
        bin_alias = work_dir / 'sbin'
        bin_alias.symlink_to(binaries, target_is_directory=True)
        environment['SAFERM_INSTALL_DIR'] = str(applications)
        environment['SAFERM_BIN_DIR'] = str(binaries)
        environment['PATH'] = str(bin_alias) + os.pathsep + environment['PATH']
    elif system == 'windows':
        environment['SAFERM_INSTALL_DIR'] = str(work_dir / 'SafeRM Programs')
        environment['SAFERM_TEST_INSTALLER_URL'] = server_url + '/install.ps1'
        environment['TEMP'] = environment['TMP'] = str(isolated_home)
    try:
        if previous_release_dir:
            environment['SAFERM_VERSION'] = previous_version
            installer_result = run_installer(installer_script, environment, system, work_dir / 'previous.log')
            assert installer_result.returncode == 0, f'Previous version: installer exit {installer_result.returncode}'
            verify_installation(system, environment, previous_version, installer_result.stdout)
            environment.pop('SAFERM_VERSION')
        for case_name, selected_version in [('latest', None), ('reinstall', 'v' + version), ('explicit', version)]:
            if selected_version:
                environment['SAFERM_VERSION'] = selected_version
            installer_result = run_installer(installer_script, environment, system, work_dir / (case_name + '.log'))
            assert installer_result.returncode == 0, f'{case_name}: installer exit {installer_result.returncode}'
            assert 'unsandboxed' not in installer_result.stdout.lower(), installer_result.stdout
            installed_hashes = verify_installation(system, environment, version, installer_result.stdout)
            assert preservation_file.read_text() == 'Existing SafeRM data must survive installation.'
            print('PASS', case_name, flush=True)

        if system == 'windows':
            check_windows_completion(installer_script, environment, version, work_dir)

        checksums_path = download_dir / f'saferm_{version}_checksums.txt'
        valid_checksums = checksums_path.read_text()
        checksums_path.write_text('\n'.join('0' * 64 + '  ' + record.split('  ')[1] for record in valid_checksums.splitlines()) + '\n')
        installer_result = run_installer(installer_script, environment, system, work_dir / 'checksum.log')
        assert installer_result.returncode != 0, 'Bad checksum was accepted'
        assert installed_hashes == verify_installation(system, environment, version, installer_result.stdout)
        print('PASS checksum failure preserves installation', flush=True)

        checksums_path.write_text(valid_checksums)
        environment['SAFERM_VERSION'] = '999999.0.0'
        installer_result = run_installer(installer_script, environment, system, work_dir / 'unavailable.log')
        assert installer_result.returncode != 0, 'Missing release was accepted'
        assert installed_hashes == verify_installation(system, environment, version, installer_result.stdout)
        print('PASS unavailable release preserves installation', flush=True)

        environment['SAFERM_VERSION'] = '../invalid-version'
        installer_result = run_installer(installer_script, environment, system, work_dir / 'invalid-version.log')
        assert installer_result.returncode != 0, 'Invalid version was accepted'
        assert installed_hashes == verify_installation(system, environment, version, installer_result.stdout)
        print('PASS invalid version preserves installation', flush=True)

        if system == 'windows':
            install_dir = Path(environment['SAFERM_INSTALL_DIR'])
            run_uninstaller(install_dir, environment)
            assert not (install_dir / CLI_NAME).exists()
            user_path = read_value(USER_ENVIRONMENT_KEY, 'Path')
            assert str(install_dir).lower() not in [directory.lower() for directory in user_path.split(';')]
            assert preservation_file.read_text() == 'Existing SafeRM data must survive installation.'
            print('PASS uninstall removes programs and PATH, preserving user data', flush=True)
    finally:
        http_server.shutdown()
        http_server.server_close()
        server_thread.join()


def first_question(executable, home, environment):
    """Permanent: the first launch shows one native question, owned by the SafeRM window, with the
    catalog's question, Yes and No, and Yes as its default. While it is open, the Run value stays
    absent, SafeRM Notify does not start, and no setup is recorded. Ending SafeRM while it is open
    leaves the same state."""
    process_id = open_application(executable, environment)
    try:
        await_question(process_id, home)
        time.sleep(SETTLE_SECONDS)
        check_unregistered(home, 'While the question is open')
    finally:
        end_process(process_id)
    check_unregistered(home, 'After SafeRM ended before an answer')
    print('PASS packaged consent: the first launch asks, and nothing happens before an answer, even when SafeRM ends', flush=True)


def refusal(executable, home, environment):
    """Permanent: the launch after an unanswered question asks again. No records the refusal, keeps
    SafeRM open with its window, and registers and starts nothing, and a pending request is shown in
    Operations with Approve and Deny. Reopening SafeRM asks nothing, and the Run value stays absent
    and SafeRM Notify stopped."""
    save_pending_request(executable, home, environment, home)
    process_id = open_application(executable, environment)
    try:
        answer(await_question(process_id, home), IDNO)
        setup_record = await_marker(home, 'No recorded nothing')
        assert setup_record == REFUSAL, f'No recorded {setup_record!r}'
        assert is_running(process_id) and read_main_window(process_id), 'SafeRM closed after No'
        check_stopped(None, 'After No')
        check_pending_row(process_id, environment)
    finally:
        close_application(process_id)
    process_id = open_application(executable, environment)
    try:
        await_unasked(process_id)
        check_stopped(None, 'After reopening')
        assert read_marker(home) == REFUSAL, f'Reopening changed the setup record to {read_marker(home)!r}'
    finally:
        close_application(process_id)
    print('PASS packaged consent: the next launch asks again; No is recorded, SafeRM stays usable, and reopening honors it', flush=True)


def acceptance(executable, home, environment):
    """Permanent: from a fresh state, Yes writes a Run value whose command line is exactly the installed
    saferm-notify.exe, starts one SafeRM Notify from that file, and records the file as completed setup.
    Closing and reopening SafeRM asks nothing and keeps that one SafeRM Notify running. Return the
    Run value."""
    notifier = executable.with_name(NOTIFIER_NAME)
    setup_marker(home).unlink()
    process_id = open_application(executable, environment)
    try:
        answer(await_question(process_id, home), IDYES)
        notifiers = await_notifiers('Yes started no SafeRM Notify')
        run_value = await_run_value('Yes wrote no Run value')
        setup_record = await_marker(home, 'Yes recorded no setup')
    finally:
        close_application(process_id)
    run_arguments = split_command(run_value)
    assert len(run_arguments) == 1 and same_path(run_arguments[0], notifier), f'The Run value {run_value!r} does not start {notifier}'
    assert len(notifiers) == 1 and same_path(notifiers[0][1], notifier), f'Running SafeRM Notify processes: {notifiers}'
    assert same_path(setup_record, notifier), f'Setup recorded {setup_record!r}'
    process_id = open_application(executable, environment)
    try:
        await_unasked(process_id)
        assert list_processes(NOTIFIER_NAME) == notifiers, f'Running SafeRM Notify processes: {list_processes(NOTIFIER_NAME)}'
        assert read_value(RUN_KEY, RUN_VALUE) == run_value, f'Reopening changed the Run value to {read_value(RUN_KEY, RUN_VALUE)!r}'
    finally:
        close_application(process_id)
    print('PASS packaged consent: Yes registers and starts SafeRM Notify from its installed file once, and reopening keeps it', flush=True)
    return run_value


def quit_and_reopen(executable, environment, run_value):
    """Permanent: after saferm-notify --quit, reopening SafeRM asks nothing, leaves SafeRM Notify stopped,
    and keeps the Run value."""
    shutdown = subprocess.run([executable.with_name(NOTIFIER_NAME), '--quit'], env=environment, timeout=EFFECT_SECONDS)
    assert shutdown.returncode == 0, f'SafeRM Notify shutdown exited with {shutdown.returncode}'
    deadline = time.monotonic() + EFFECT_SECONDS
    while list_processes(NOTIFIER_NAME):
        sleep_before_deadline(deadline, 'SafeRM Notify did not exit')
    process_id = open_application(executable, environment)
    try:
        await_unasked(process_id)
        check_stopped(run_value, 'After quitting SafeRM Notify and reopening SafeRM')
    finally:
        close_application(process_id)
    print('PASS packaged consent: after saferm-notify --quit, reopening SafeRM leaves it stopped', flush=True)


def startup_apps_disabled(executable, environment, run_value):
    """Permanent: with SafeRM Notify disabled in Startup apps, opening SafeRM asks nothing, starts
    nothing, and leaves it disabled."""
    import winreg
    # When the Startup apps page of Windows 11 Settings turns an app off, it records the byte 1, three zero bytes,
    # and the time of the change as a FILETIME.
    disabled_entry = bytes([1, 0, 0, 0]) + (time.time_ns() // 100 + FILETIME_UNIX_OFFSET).to_bytes(8, 'little')
    write_value(STARTUP_APPROVED_KEY, RUN_VALUE, winreg.REG_BINARY, disabled_entry)
    process_id = open_application(executable, environment)
    try:
        await_unasked(process_id)
        check_stopped(run_value, 'With SafeRM Notify disabled in Startup apps')
        assert read_value(STARTUP_APPROVED_KEY, RUN_VALUE) == disabled_entry, 'SafeRM changed the Startup apps entry'
    finally:
        close_application(process_id)
    delete_value(STARTUP_APPROVED_KEY, RUN_VALUE)
    print('PASS packaged consent: SafeRM leaves SafeRM Notify disabled in Startup apps and stopped', flush=True)


def prior_setups(executable, home, environment, run_value, temporary, development_app):
    """Permanent: a recorded path without the Run value, a Run value without a recorded setup, a GUI
    without SafeRM Notify beside it, and a development build beside SafeRM Notify each open without a
    question, leave the Run value as it was, and start no SafeRM Notify."""
    import winreg
    delete_value(RUN_KEY, RUN_VALUE)
    lone_application = temporary / 'Without SafeRM Notify' / APPLICATION_NAME
    lone_application.parent.mkdir()
    shutil.copy2(executable, lone_application)
    launches = [('a recorded path without the Run value', executable, None),
                ('a Run value without a recorded setup', executable, run_value),
                ('a GUI without SafeRM Notify beside it', lone_application, None)]
    if development_app:
        development_copy = temporary / 'Development build' / APPLICATION_NAME
        development_copy.parent.mkdir()
        shutil.copy2(development_app, development_copy)
        shutil.copy2(executable.with_name(NOTIFIER_NAME), development_copy.with_name(NOTIFIER_NAME))
        launches.append(('a development build beside SafeRM Notify', development_copy, None))
    for position, (launch_name, launched_application, prior_run_value) in enumerate(launches):
        # The first launch keeps the path that the acceptance recorded.
        if position:
            setup_marker(home).unlink(missing_ok=True)
        if prior_run_value:
            write_value(RUN_KEY, RUN_VALUE, winreg.REG_SZ, prior_run_value)
        process_id = open_application(launched_application, environment)
        try:
            await_unasked(process_id)
            check_stopped(prior_run_value, f'With {launch_name}')
        finally:
            close_application(process_id)
        delete_value(RUN_KEY, RUN_VALUE)
        print(f'PASS packaged consent: SafeRM asks nothing and registers nothing with {launch_name}', flush=True)


def check_notify_consent(executable, development_app):
    """Run the packaged consent cases against the installed desktop app at the supplied path, and against
    a development build when one is supplied, with a temporary home directory."""
    require_consent_account(executable)
    with tempfile.TemporaryDirectory() as temporary_name:
        temporary = Path(temporary_name)
        home = temporary / 'home'
        home.mkdir()
        environment = dict(os.environ, USERPROFILE=str(home))
        try:
            first_question(executable, home, environment)
            refusal(executable, home, environment)
            run_value = acceptance(executable, home, environment)
            quit_and_reopen(executable, environment, run_value)
            startup_apps_disabled(executable, environment, run_value)
            prior_setups(executable, home, environment, run_value, temporary, development_app)
        finally:
            reset_consent(home)


def check_setup_resource(setup, version):
    """Permanent: the release's installer has an English version resource with ProductName SafeRM,
    CompanyName Shulem Deen, and the release version as ProductVersion and FileVersion. Its numeric
    product version is the release version followed by .0."""
    version_resource = read_version_resource(setup)
    assert version_resource == {'ProductName': PRODUCT_NAME, 'CompanyName': PUBLISHER, 'ProductVersion': version,
                                'FileVersion': version, 'NumericVersion': version + '.0'}, version_resource
    print('PASS installed release: setup carries the product name, company, and release version', flush=True)


def check_installation(setup, version, install_dir, signtool):
    """Permanent: the installer records DisplayName SafeRM, Publisher Shulem Deen, DisplayVersion the
    release version, and Language 1033 in the user's 64-bit Installed apps key, with an UninstallString
    whose command line is exactly the installed Uninstall.exe. The Start menu shortcut targets the
    installed saferm-app.exe. With SignTool supplied, it accepts setup and every program in the
    installation directory and reports the signer and a timestamp for each. saferm resolves to the
    installed CLI through the user's PATH, where saferm version reports the release version."""
    import winreg
    installed_fields = {value_name: read_value(INSTALLED_APPS_KEY, value_name) for value_name in ['DisplayName', 'Publisher', 'DisplayVersion', 'Language']}
    assert installed_fields == {'DisplayName': PRODUCT_NAME, 'Publisher': PUBLISHER, 'DisplayVersion': version, 'Language': LANGUAGE}, installed_fields
    uninstall_arguments = split_command(read_value(INSTALLED_APPS_KEY, 'UninstallString'))
    assert len(uninstall_arguments) == 1 and same_path(uninstall_arguments[0], install_dir / UNINSTALLER_NAME), uninstall_arguments
    shortcut_script = '(New-Object -ComObject WScript.Shell).CreateShortcut($env:SAFERM_TEST_FILE).TargetPath'
    shortcut_target = subprocess.run(['powershell', '-NoProfile', '-NonInteractive', '-Command', shortcut_script], env=dict(os.environ, SAFERM_TEST_FILE=str(start_menu_shortcut())),
                                     capture_output=True, text=True, timeout=120, check=True).stdout.strip()
    assert same_path(shortcut_target, install_dir / APPLICATION_NAME), shortcut_target
    if signtool:
        installed_programs = [installed_file for installed_file in install_dir.iterdir() if read_file_start(installed_file) == b'MZ']
        assert {installed_file.name for installed_file in installed_programs} >= {APPLICATION_NAME, NOTIFIER_NAME, CLI_NAME, UNINSTALLER_NAME}, installed_programs
        for signed_file in [setup] + installed_programs:
            check_signature(signtool, signed_file)
    machine_path = winreg.ExpandEnvironmentStrings(read_value(MACHINE_ENVIRONMENT_KEY, 'Path', winreg.HKEY_LOCAL_MACHINE) or '')
    resolved_cli = shutil.which('saferm', path=';'.join([machine_path] + read_user_path()))
    assert resolved_cli and same_path(resolved_cli, install_dir / CLI_NAME), f'saferm resolves to {resolved_cli}'
    reported_version = run_cli(install_dir, 'version')['version']
    assert reported_version == version, f'saferm version reports {reported_version}'
    print('PASS installed release: Installed apps, the shortcut, PATH, and saferm version name this release' + (', and every program is signed' if signtool else ''), flush=True)


def check_unopened_uninstall(install_dir):
    """Permanent: the registered uninstall command run with /S starts the uninstaller that performs the
    removal, which exits with status 0. It has removed the programs, Uninstall.exe, the installation
    directory, the Installed apps and SafeRM keys, the shortcut, and the PATH directory. An unrelated
    class registration, go-toast's default class registered to another program, an unrelated PATH
    directory, and the SafeRM data directory remain."""
    import winreg
    # go-toast registers its default class with the unquoted path of the program that registers it.
    other_notifier = str(install_dir.parent / 'Other Notifier' / 'notifier.exe')
    write_value(TOAST_CLASS_SERVER, '', winreg.REG_SZ, other_notifier)
    uninstall()
    check_removed(install_dir, 'After uninstalling an unopened installation')
    assert read_value(TOAST_CLASS_SERVER, '') == other_notifier, "The uninstall changed go-toast's default class of another program"
    print('PASS installed release: the registered uninstall command removes SafeRM and leaves unrelated registrations and data', flush=True)


def check_shortcut_refusal(setup, version, earlier_setup, earlier_version, install_dir):
    """Permanent: the Start menu shortcut opens SafeRM from the installation, and its question appears,
    and No records the refusal. With a candidate under a lower version, that candidate is installed
    first, with the lower version in Installed apps, and after No, the release's installer run with /S
    over that installation keeps the refusal in the setup marker. Without one, as for release 0.0.0, the
    release is installed directly. Installed apps and saferm version then report the release's version,
    and the refusal stays: SafeRM opens without a question, and the Run value stays absent and SafeRM
    Notify stopped."""
    installed_application = install_dir / APPLICATION_NAME
    install(earlier_setup or setup, install_dir)
    if earlier_setup:
        earlier_display_version = read_value(INSTALLED_APPS_KEY, 'DisplayVersion')
        assert earlier_display_version == earlier_version, f'Installed apps reports the earlier build as {earlier_display_version}'
    os.startfile(start_menu_shortcut())
    deadline = time.monotonic() + EFFECT_SECONDS
    while not (shortcut_processes := [found_id for found_id, found_path in list_processes(APPLICATION_NAME) if same_path(found_path, installed_application)]):
        sleep_before_deadline(deadline, 'The shortcut started no SafeRM')
    process_id = shortcut_processes[0]
    try:
        answer(await_question(process_id, Path.home()), IDNO)
        setup_record = await_marker(Path.home(), 'No recorded nothing')
        assert setup_record == REFUSAL, f'No recorded {setup_record!r}'
    finally:
        close_application(process_id)
    if earlier_setup:
        install(setup, install_dir)
        # SafeRM also asks nothing with a recorded path, so only the marker shows that the installer kept the refusal itself.
        assert read_marker(Path.home()) == REFUSAL, f'After the upgrade, the setup record is {read_marker(Path.home())!r}'
    when = 'After the upgrade over the refusal' if earlier_setup else 'After the refusal'
    installed_versions = (read_value(INSTALLED_APPS_KEY, 'DisplayVersion'), run_cli(install_dir, 'version')['version'])
    assert installed_versions == (version, version), f'{when}, Installed apps and saferm version report {installed_versions}'
    process_id = open_application(installed_application, dict(os.environ))
    try:
        await_unasked(process_id)
        check_stopped(None, when)
    finally:
        close_application(process_id)
    if earlier_setup:
        print('PASS installed release: the shortcut opens SafeRM, and an upgrade over No keeps the refusal', flush=True)
    else:
        print('PASS installed release: the shortcut opens SafeRM, and No stays recorded; with no lower version, no upgrade runs', flush=True)


def check_locked_uninstall(install_dir):
    """Permanent: while SafeRM runs from the installation, the registered uninstall command run with /S
    starts the uninstaller that performs the removal, and that uninstaller exits with a nonzero status.
    It leaves the Installed apps entry in place, with an uninstall command that still names the
    installed Uninstall.exe, and that file in place."""
    process_id = open_application(install_dir / APPLICATION_NAME, dict(os.environ))
    try:
        await_unasked(process_id)
        removal_status = run_registered_uninstall()
        assert removal_status != 0, 'The uninstaller reported success while SafeRM ran'
        uninstall_command = read_value(INSTALLED_APPS_KEY, 'UninstallString')
        assert uninstall_command, 'The uninstall removed its Installed apps entry while SafeRM ran'
        uninstall_arguments = split_command(uninstall_command)
        assert len(uninstall_arguments) == 1 and same_path(uninstall_arguments[0], install_dir / UNINSTALLER_NAME), uninstall_arguments
        assert (install_dir / UNINSTALLER_NAME).is_file(), 'The uninstall removed the uninstaller while SafeRM ran'
    finally:
        close_application(process_id)
    print('PASS installed release: an uninstall while SafeRM runs keeps the uninstall available', flush=True)


def check_notifier_uninstall(install_dir):
    """Permanent: after Yes and an approval notification that Windows keeps in its notification history
    for the pending request, the registered uninstall command starts an uninstaller that exits with
    status 0. It also stops SafeRM Notify and removes the Run value, the setup marker, SafeRM Notify's
    app registration, its activator class, go-toast's default class, which SafeRM Notify registered to
    itself, and the notification icon in the user's temporary directory. It leaves the configuration
    file as it was. Return the ID of a delete recorded
    before the uninstall, with its file, that file's SHA-256, and the configuration from before the
    uninstall."""
    installed_application, notifier, environment = install_dir / APPLICATION_NAME, install_dir / NOTIFIER_NAME, dict(os.environ)
    app_name = CATALOG['notification']['appName']
    app_registration = f'{APP_REGISTRATIONS_KEY}\\{app_name}'
    setup_marker(Path.home()).unlink()
    earlier_endpoint = read_notification_endpoint()
    process_id = open_application(installed_application, environment)
    try:
        answer(await_question(process_id, Path.home()), IDYES)
        await_notifiers('Yes started no SafeRM Notify')
        run_arguments = split_command(await_run_value('Yes wrote no Run value'))
        assert len(run_arguments) == 1 and same_path(run_arguments[0], notifier), f'The Run value starts {run_arguments}'
        # The CLI sends a request only to a SafeRM Notify that has published its endpoint.
        await_notification_endpoint(earlier_endpoint)
        reviewed_file = save_pending_request(installed_application, Path.home(), environment, install_dir.parent)
        await_notification(reviewed_file.name, 'Windows kept no notification of the pending request')
    finally:
        close_application(process_id)
    # SafeRM Notify registers itself and saves its icon before it asks Windows to show a notification.
    activator = read_value(app_registration, 'CustomActivator')
    assert activator, 'SafeRM Notify registered no activator'
    icon = Path(os.environ['TEMP']) / f'{app_name}{activator}.png'
    assert icon.is_file(), f'SafeRM Notify saved no notification icon as {icon}'
    activator_class = f'{CLASSES_KEY}\\{activator}'
    activator_command = read_value(activator_class + '\\LocalServer32', '')
    assert activator_command and same_path(split_command(activator_command)[0], notifier), activator_command
    toast_command = read_value(TOAST_CLASS_SERVER, '')
    # go-toast stores the notifier's path, unquoted, as the whole command of its default class.
    assert toast_command is not None and same_path(toast_command, notifier), f"go-toast's default class starts {toast_command!r}"
    disposable_file = install_dir.parent / 'disposable document.txt'
    disposable_file.write_text(f'Recoverable after reinstall {uuid.uuid4()}\n', encoding='utf-8')
    disposable_digest = checksum(disposable_file)
    deleted = run_cli(install_dir, 'delete', disposable_file, 'Checking reinstall')
    assert deleted['status'] == 1 and not disposable_file.exists(), deleted
    configuration_text = CONFIGURATION_FILE.read_text(encoding='utf-8')
    assert list_processes(NOTIFIER_NAME), 'SafeRM Notify stopped before the uninstall'
    uninstall()
    check_removed(install_dir, 'After uninstalling an installation with SafeRM Notify set up')
    assert CONFIGURATION_FILE.read_text(encoding='utf-8') == configuration_text, 'The uninstall changed the configuration'
    assert not list_processes(NOTIFIER_NAME), 'The uninstall left SafeRM Notify running'
    assert not key_exists(app_registration), 'The uninstall left the app registration'
    assert not key_exists(activator_class), 'The uninstall left the activator class'
    assert not key_exists(f'{CLASSES_KEY}\\{TOAST_CLASS}'), "The uninstall left go-toast's default class"
    assert not icon.exists(), 'The uninstall left the notification icon'
    print('PASS installed release: the uninstall stops SafeRM Notify and removes its registrations and icon', flush=True)
    return deleted['id'], disposable_file, disposable_digest, configuration_text


def check_reinstall_restore(setup, install_dir, deleted_id, disposable_file, disposable_digest, configuration_text):
    """Permanent: reinstalling over the preserved data keeps the configuration file as it was before the
    uninstall, finds the delete recorded before the uninstall, and restores its file with the original
    SHA-256."""
    install(setup, install_dir)
    assert CONFIGURATION_FILE.read_text(encoding='utf-8') == configuration_text, 'Reinstall changed the configuration'
    recorded = run_cli(install_dir, 'view', str(deleted_id))
    assert recorded['id'] == deleted_id and recorded['status'] == 1, recorded
    run_cli(install_dir, 'restore', str(deleted_id))
    assert checksum(disposable_file) == disposable_digest, 'The restored file differs from the deleted one'
    print('PASS installed release: reinstall keeps the configuration and history and restores the deleted file', flush=True)


def check_unopened_installation(setup, version, work_dir, signtool):
    """Run the cases of an installation in the supplied work directory that is never opened: setup's
    version resource, the installation's records and signatures, and its uninstall."""
    install_dir = work_dir / INSTALL_DIRECTORY_NAME
    original_user_path = prepare_account(work_dir)
    try:
        check_setup_resource(setup, version)
        install(setup, install_dir)
        check_installation(setup, version, install_dir, signtool)
        check_unopened_uninstall(install_dir)
    finally:
        restore_account(original_user_path)


def check_desktop_cases(setup, version, earlier_setup, earlier_version, work_dir):
    """Run the cases of an installation in the supplied work directory that need the account's desktop:
    the shortcut and the refusal, over an upgrade from the supplied candidate under a lower version when
    there is one, the uninstall while SafeRM runs, the uninstall after Yes and a notification, and the
    restore after reinstall."""
    install_dir = work_dir / INSTALL_DIRECTORY_NAME
    original_user_path = prepare_account(work_dir)
    try:
        check_shortcut_refusal(setup, version, earlier_setup, earlier_version, install_dir)
        check_locked_uninstall(install_dir)
        deleted_id, disposable_file, disposable_digest, configuration_text = check_notifier_uninstall(install_dir)
        check_reinstall_restore(setup, install_dir, deleted_id, disposable_file, disposable_digest, configuration_text)
    finally:
        reset_consent(Path.home())
        restore_account(original_user_path)
        CONFIGURATION_FILE.unlink(missing_ok=True)


def check_upgrade(setup, version, work_dir, signtool, previous_setup):
    """Permanent: with a previous release that has recorded a delete, the release's installer run with /S
    over it leaves one SafeRM entry in Installed apps, which meets the product and signature cases, and
    the delete stays in the history."""
    import winreg
    install_dir = work_dir / INSTALL_DIRECTORY_NAME
    original_user_path = prepare_account(work_dir)
    try:
        install(previous_setup, install_dir)
        history_file = work_dir / 'history document.txt'
        history_file.write_text('Recorded by the previous release.\n', encoding='utf-8')
        deleted = run_cli(install_dir, 'delete', history_file, 'Checking the upgrade')
        install(setup, install_dir)
        with winreg.OpenKey(winreg.HKEY_CURRENT_USER, UNINSTALL_KEY, 0, winreg.KEY_READ | winreg.KEY_WOW64_64KEY) as uninstall_key:
            entry_names = [winreg.EnumKey(uninstall_key, position) for position in range(winreg.QueryInfoKey(uninstall_key)[0])]
        safe_rm_entries = [entry_name for entry_name in entry_names if read_value(f'{UNINSTALL_KEY}\\{entry_name}', 'DisplayName') == PRODUCT_NAME]
        assert safe_rm_entries == ['SafeRM'], safe_rm_entries
        check_installation(setup, version, install_dir, signtool)
        assert run_cli(install_dir, 'view', str(deleted['id']))['id'] == deleted['id'], 'The upgrade lost the history'
    finally:
        restore_account(original_user_path)
    print('PASS installed release: an upgrade over the previous release leaves one entry and its history', flush=True)


def check_release(release_dir, version, work_dir, signatures, desktop, earlier_candidate_dir, earlier_candidate_version, previous_release_dir, previous_version):
    """Run the installed release cases with the release's installer for this machine, each installation
    in its own folder of the work directory. desktop adds the cases that need the desktop, with the
    upgrade over No when a candidate under a lower version is supplied."""
    require_release_account(desktop)
    setup = find_setup(release_dir, version)
    signtool = find_signtool() if signatures == 'verify' else None
    check_unopened_installation(setup, version, work_dir / 'unopened', signtool)
    if desktop:
        earlier_setup = earlier_candidate_dir and find_setup(earlier_candidate_dir, earlier_candidate_version)
        check_desktop_cases(setup, version, earlier_setup, earlier_candidate_version, work_dir / 'desktop')
    if previous_release_dir:
        check_upgrade(setup, version, work_dir / 'upgrade', signtool, find_setup(previous_release_dir, previous_version))


def check_signing_failure(binary_dir):
    """Permanent: compiling the installer with an uninstaller signing command that fails stops makensis
    with a nonzero status and leaves no installer, after that command has received the uninstaller."""
    with tempfile.TemporaryDirectory() as build_name:
        build_dir = Path(build_name)
        for program_name in [APPLICATION_NAME, NOTIFIER_NAME, CLI_NAME]:
            shutil.copy2(binary_dir / program_name, build_dir / program_name)
        # The failing signing command copies the file that it receives, which must be the uninstaller, to
        # received_file, and then exits with status 1.
        received_file = build_dir / 'received-uninstaller'
        if os.name == 'nt':
            signing_script = build_dir / 'failing-signing.cmd'
            signing_script.write_text(f'@copy /b "%~1" "{received_file}" > nul\r\n@exit /b 1\r\n', encoding='utf-8')
            failing_command = f'cmd /c call "{signing_script}"'
        else:
            signing_script = build_dir / 'failing-signing.sh'
            signing_script.write_text(f'cp "$1" \'{received_file}\'\nexit 1\n', encoding='utf-8')
            failing_command = f'/bin/sh "{signing_script}"'
        compilation = subprocess.run(['makensis', f'-DBUILD_DIR={build_dir}', '-DTARGET_ARCH=amd64', '-DPRODUCT_VERSION=0.1.0',
                                      f'-DUNINSTALLER_SIGNING_COMMAND={failing_command}', str(REPOSITORY / 'build' / 'windows' / 'installer.nsi')],
                                     capture_output=True, text=True, timeout=SETUP_SECONDS)
        assert compilation.returncode != 0, 'makensis finished although the uninstaller signing command failed'
        assert not list(build_dir.glob('*-setup.exe')), 'makensis left an installer although the uninstaller signing command failed'
        assert received_file.is_file() and read_file_start(received_file) == b'MZ', 'The failing uninstaller signing command received no program'
    print('PASS release signing: a failing uninstaller signing command stops the installer compilation', flush=True)


def sleep_before_deadline(deadline, failure_text):
    """Stop with the failure text once the supplied time.monotonic() deadline has passed, and otherwise
    sleep for POLL_SECONDS."""
    assert time.monotonic() < deadline, failure_text
    time.sleep(POLL_SECONDS)


def read_file_start(file_path):
    """Return the first two bytes of the file, which are MZ for a Windows program."""
    with file_path.open('rb') as program_file:
        return program_file.read(2)


def same_path(first_path, second_path):
    """Report whether two Windows paths name the same file, ignoring case and separators."""
    return os.path.normcase(os.path.normpath(str(first_path))) == os.path.normcase(os.path.normpath(str(second_path)))


def split_command(command_line):
    """Return the arguments that Windows reads from the supplied command line."""
    kernel32, _, _, shell32 = load_windows()
    argument_count = ctypes.c_int()
    arguments = shell32.CommandLineToArgvW(command_line, ctypes.byref(argument_count))
    split_arguments = [arguments[position] for position in range(argument_count.value)]
    kernel32.LocalFree(arguments)
    return split_arguments


def list_processes(image_name):
    """Return the ID and executable path of each running process whose file is named as supplied."""
    kernel32, _, _, _ = load_windows()
    process_ids = (wintypes.DWORD * 8192)()
    filled_bytes = wintypes.DWORD()
    assert kernel32.K32EnumProcesses(process_ids, ctypes.sizeof(process_ids), ctypes.byref(filled_bytes)), ctypes.WinError(ctypes.get_last_error())
    matching_processes = []
    for process_id in process_ids[:filled_bytes.value // ctypes.sizeof(wintypes.DWORD)]:
        # 0x1000 is PROCESS_QUERY_LIMITED_INFORMATION.
        process_handle = kernel32.OpenProcess(0x1000, False, process_id)
        if not process_handle:
            continue
        image_path = ctypes.create_unicode_buffer(32768)
        if kernel32.QueryFullProcessImageNameW(process_handle, 0, image_path, ctypes.byref(wintypes.DWORD(len(image_path)))):
            if Path(image_path.value).name.lower() == image_name.lower():
                matching_processes.append((process_id, image_path.value))
        kernel32.CloseHandle(process_handle)
    return matching_processes


def is_running(process_id):
    """Report whether the process with the supplied ID is still running."""
    kernel32, _, _, _ = load_windows()
    process_handle = kernel32.OpenProcess(0x1000, False, process_id)
    if not process_handle:
        return False
    exit_code = wintypes.DWORD()
    kernel32.GetExitCodeProcess(process_handle, ctypes.byref(exit_code))
    kernel32.CloseHandle(process_handle)
    # 259 is STILL_ACTIVE.
    return exit_code.value == 259


def await_exit(process_id):
    """Report whether the process with the supplied ID ends within EFFECT_SECONDS."""
    deadline = time.monotonic() + EFFECT_SECONDS
    while is_running(process_id):
        if time.monotonic() >= deadline:
            return False
        time.sleep(POLL_SECONDS)
    return True


def end_process(process_id):
    """End the process with the supplied ID, without its child processes, and wait until it has ended."""
    kernel32, _, _, _ = load_windows()
    # 0x0001 is PROCESS_TERMINATE.
    process_handle = kernel32.OpenProcess(0x1001, False, process_id)
    if process_handle:
        kernel32.TerminateProcess(process_handle, 1)
        kernel32.CloseHandle(process_handle)
    assert await_exit(process_id), f'Process {process_id} did not end'


def await_notifiers(failure_text):
    """Wait until SafeRM Notify runs, and return the ID and executable path of each of its processes.
    Stop with the failure text after EFFECT_SECONDS."""
    deadline = time.monotonic() + EFFECT_SECONDS
    while not (notifiers := list_processes(NOTIFIER_NAME)):
        sleep_before_deadline(deadline, failure_text)
    return notifiers


def read_notification_endpoint():
    """Return the text of the file where SafeRM Notify publishes its listener's endpoint, or None when
    there is no such file."""
    try:
        return NOTIFICATION_ENDPOINT_FILE.read_text(encoding='utf-8')
    except FileNotFoundError:
        return None


def await_notification_endpoint(earlier_endpoint):
    """Wait until SafeRM Notify publishes an endpoint other than the supplied earlier one, which is None
    when there was none. SafeRM Notify publishes a new token each time its listener starts accepting
    requests. Stop after EFFECT_SECONDS."""
    deadline = time.monotonic() + EFFECT_SECONDS
    while read_notification_endpoint() in (None, earlier_endpoint):
        sleep_before_deadline(deadline, 'SafeRM Notify published no endpoint for requests')


def read_value(key_path, value_name, root=None):
    """Return the data of the named value below the registry key path, in the 64-bit view of the
    current user's registry unless another root is supplied, or None when the value is absent."""
    import winreg
    try:
        with winreg.OpenKey(root or winreg.HKEY_CURRENT_USER, key_path, 0, winreg.KEY_QUERY_VALUE | winreg.KEY_WOW64_64KEY) as registry_key:
            return winreg.QueryValueEx(registry_key, value_name)[0]
    except FileNotFoundError:
        return None


def await_run_value(failure_text):
    """Wait until SafeRM Notify's Run value exists, and return its data. Stop with the failure text after
    EFFECT_SECONDS."""
    deadline = time.monotonic() + EFFECT_SECONDS
    while (run_value := read_value(RUN_KEY, RUN_VALUE)) is None:
        sleep_before_deadline(deadline, failure_text)
    return run_value


def key_exists(key_path):
    """Report whether the registry key path exists in the 64-bit view of the current user's registry."""
    import winreg
    try:
        winreg.OpenKey(winreg.HKEY_CURRENT_USER, key_path, 0, winreg.KEY_READ | winreg.KEY_WOW64_64KEY).Close()
    except FileNotFoundError:
        return False
    return True


def write_value(key_path, value_name, value_type, value_data):
    """Write the value to the registry key path in the 64-bit view of the current user's registry,
    creating the key when it is absent."""
    import winreg
    with winreg.CreateKeyEx(winreg.HKEY_CURRENT_USER, key_path, 0, winreg.KEY_SET_VALUE | winreg.KEY_WOW64_64KEY) as registry_key:
        winreg.SetValueEx(registry_key, value_name, 0, value_type, value_data)


def delete_value(key_path, value_name):
    """Delete the named value from the registry key path in the 64-bit view of the current user's
    registry when it exists."""
    import winreg
    try:
        with winreg.OpenKey(winreg.HKEY_CURRENT_USER, key_path, 0, winreg.KEY_SET_VALUE | winreg.KEY_WOW64_64KEY) as registry_key:
            winreg.DeleteValue(registry_key, value_name)
    except FileNotFoundError:
        pass


def read_user_path():
    """Return the directories of the user's PATH in the registry, with environment variables expanded."""
    import winreg
    user_path = read_value(USER_ENVIRONMENT_KEY, 'Path') or ''
    return [directory for directory in winreg.ExpandEnvironmentStrings(user_path).split(';') if directory]


def read_user_path_type():
    """Return the registry type of the user's PATH value."""
    import winreg
    with winreg.OpenKey(winreg.HKEY_CURRENT_USER, USER_ENVIRONMENT_KEY) as registry_key:
        return winreg.QueryValueEx(registry_key, 'Path')[1]


def read_messages(process_id):
    """Return the visible native message windows of the process."""
    return [window for window, class_name in list_windows(process_id) if class_name == MESSAGE_WINDOW_CLASS]


def read_message_text(message):
    """Return the text of the native message window."""
    _, _, user32, _ = load_windows()
    message_text = ctypes.create_unicode_buffer(4096)
    user32.GetDlgItemTextW(message, MESSAGE_TEXT, message_text, len(message_text))
    return message_text.value


def read_default_button(message):
    """Return the ID of the default button of the native message window, or None when it names
    none."""
    _, _, user32, _ = load_windows()
    default_button = user32.SendMessageW(message, DM_GETDEFID, 0, 0)
    return default_button & 0xFFFF if default_button >> 16 == DC_HASDEFID else None


def read_window_title(window):
    """Return the title of the window."""
    _, _, user32, _ = load_windows()
    window_title = ctypes.create_unicode_buffer(1024)
    user32.GetWindowTextW(window, window_title, len(window_title))
    return window_title.value


def read_main_window(process_id):
    """Return the visible window of the process that has SafeRM's title and is not a native message, or
    None."""
    for window, class_name in list_windows(process_id):
        if class_name != MESSAGE_WINDOW_CLASS and read_window_title(window) == LABELS['appName']:
            return window
    return None


def setup_marker(home):
    """Return the setup marker under the supplied home directory."""
    return home / '.saferm' / 'notifications.setup'


def setup_log(home):
    """Return SafeRM's setup log under the supplied home directory, where it records any failure of
    SafeRM Notify's setup."""
    return home / '.saferm' / 'notifications.log'


def read_marker(home):
    """Return the contents of the setup marker under the supplied home directory without surrounding
    white space, or None when it is absent."""
    try:
        return setup_marker(home).read_text(encoding='utf-8').strip()
    except FileNotFoundError:
        return None


def await_marker(home, failure_text):
    """Wait until the setup marker under the supplied home directory holds a record, and return the
    record. Stop with the failure text after EFFECT_SECONDS."""
    deadline = time.monotonic() + EFFECT_SECONDS
    while not (setup_record := read_marker(home)):
        sleep_before_deadline(deadline, failure_text)
    return setup_record


def open_application(executable, environment):
    """Start SafeRM from the supplied desktop app with the supplied environment, outside any job, so that
    a SafeRM Notify that it starts outlives it. Return the process ID."""
    return subprocess.Popen([str(executable)], env=environment).pid


def close_application(process_id):
    """Close the SafeRM window of the process and wait until SafeRM has exited, ending SafeRM alone when
    it does not exit by itself."""
    _, _, user32, _ = load_windows()
    main_window = read_main_window(process_id)
    if main_window:
        user32.PostMessageW(main_window, WM_CLOSE, 0, 0)
    if not await_exit(process_id):
        end_process(process_id)


def await_question(process_id, home):
    """Wait for SafeRM to show a native message, require it to be SafeRM Notify's question, owned by the
    SafeRM window, with Yes and No and Yes as its default, and return it. When SafeRM exits or shows no
    message in time, the failure includes the desktop report with SafeRM's setup log under the
    supplied home directory."""
    _, _, user32, _ = load_windows()
    deadline = time.monotonic() + EFFECT_SECONDS
    while not (questions := read_messages(process_id)):
        assert is_running(process_id), 'SafeRM exited without asking\n' + describe_desktop(process_id, setup_log(home))
        assert time.monotonic() < deadline, 'SafeRM asked nothing\n' + describe_desktop(process_id, setup_log(home))
        time.sleep(POLL_SECONDS)
    assert len(questions) == 1, f'SafeRM showed {len(questions)} native messages'
    question = questions[0]
    question_text = read_message_text(question)
    assert question_text == CATALOG['dialog']['notifyConsent'], question_text
    # 4 is GW_OWNER.
    owner = user32.GetWindow(question, 4)
    # SafeRM shows its window once the page has loaded, which can be after the question appears.
    deadline = time.monotonic() + EFFECT_SECONDS
    while not (main_window := read_main_window(process_id)):
        sleep_before_deadline(deadline, 'SafeRM showed no window while asking')
    assert owner and owner == main_window, 'The question is not owned by the SafeRM window'
    assert user32.GetDlgItem(question, IDYES) and user32.GetDlgItem(question, IDNO), 'The question lacks Yes or No'
    assert not user32.GetDlgItem(question, IDOK) and not user32.GetDlgItem(question, IDCANCEL), 'The question offers OK or Cancel'
    assert read_default_button(question) == IDYES, f"The question's default button is {read_default_button(question)}"
    return question


def answer(question, button):
    """Press the button of the question that has the supplied ID."""
    _, _, user32, _ = load_windows()
    user32.PostMessageW(question, WM_COMMAND, button, 0)


def await_unasked(process_id):
    """Wait for the SafeRM window, and require that SafeRM shows no native message until SETTLE_SECONDS
    have passed after it appeared."""
    deadline = time.monotonic() + EFFECT_SECONDS
    while not read_main_window(process_id):
        assert is_running(process_id), 'SafeRM exited without its window'
        assert not read_messages(process_id), 'SafeRM showed a native message'
        sleep_before_deadline(deadline, 'SafeRM showed no window')
    settle_deadline = time.monotonic() + SETTLE_SECONDS
    while time.monotonic() < settle_deadline:
        assert not read_messages(process_id), 'SafeRM showed a native message'
        time.sleep(POLL_SECONDS)


def check_unregistered(home, when):
    """Require that the Run value is absent, that no SafeRM Notify runs, and that no setup is recorded
    under the supplied home directory."""
    assert read_value(RUN_KEY, RUN_VALUE) is None, f'{when}: SafeRM Notify is registered'
    assert not list_processes(NOTIFIER_NAME), f'{when}: SafeRM Notify is running'
    assert read_marker(home) is None, f'{when}: setup is recorded as {read_marker(home)!r}'


def check_stopped(run_value, when):
    """Require that the Run value holds the supplied data, or is absent for None, and that no SafeRM
    Notify starts within SETTLE_SECONDS."""
    assert read_value(RUN_KEY, RUN_VALUE) == run_value, f'{when}: the Run value is {read_value(RUN_KEY, RUN_VALUE)!r}'
    settle_deadline = time.monotonic() + SETTLE_SECONDS
    while time.monotonic() < settle_deadline:
        assert not list_processes(NOTIFIER_NAME), f'{when}: SafeRM Notify started'
        time.sleep(POLL_SECONDS)


def save_pending_request(executable, home, environment, file_directory):
    """Configure the review rule REVIEW_RULE under the supplied home directory, and save a pending delete
    of a new file in the supplied directory through the CLI beside the supplied desktop app. Return the
    file's path."""
    data_dir = home / '.saferm'
    data_dir.mkdir(exist_ok=True)
    (data_dir / 'config.toml').write_text('require-review = ' + json.dumps([REVIEW_RULE]) + '\n', encoding='utf-8')
    reviewed_file = file_directory / f'reviewed document {uuid.uuid4()}.review'
    reviewed_file.write_text('A request that waits for approval.\n', encoding='utf-8')
    pending = subprocess.run([executable.with_name(CLI_NAME), 'delete', '--json', reviewed_file, 'Checking Operations'], env=environment,
                             capture_output=True, text=True, timeout=EFFECT_SECONDS)
    assert pending.returncode == 1 and json.loads(pending.stdout)['actions'][0]['status'] == 2, pending.stdout + pending.stderr
    return reviewed_file


def await_notification(file_name, failure_text):
    """Wait until Windows keeps a notification of SafeRM that names the supplied file in its notification
    history."""
    history_environment = dict(os.environ, SAFERM_TEST_APP_ID=CATALOG['notification']['appName'])
    deadline = time.monotonic() + EFFECT_SECONDS
    while True:
        history = subprocess.run(['powershell', '-NoProfile', '-NonInteractive', '-Command', NOTIFICATION_HISTORY_SCRIPT], env=history_environment,
                                 capture_output=True, text=True, timeout=120)
        assert history.returncode == 0, 'The notification history could not be read: ' + history.stdout + history.stderr
        if file_name in history.stdout:
            return
        sleep_before_deadline(deadline, failure_text)


def check_pending_row(process_id, environment):
    """Require that the SafeRM window of the process shows an Approve and a Deny button."""
    window_environment = dict(environment, SAFERM_TEST_APP_PID=str(process_id), SAFERM_TEST_APP_NAME=LABELS['appName'],
                              SAFERM_TEST_MESSAGE_CLASS=MESSAGE_WINDOW_CLASS, SAFERM_TEST_APPROVE=LABELS['approve'],
                              SAFERM_TEST_DENY=LABELS['deny'])
    row_check = subprocess.run(['powershell', '-NoProfile', '-NonInteractive', '-Command', PENDING_ROW_SCRIPT],
                               env=window_environment, capture_output=True, text=True, timeout=300)
    assert row_check.returncode == 0, 'Operations shows no pending request: ' + row_check.stdout + row_check.stderr


def reset_consent(home):
    """End every running SafeRM and SafeRM Notify process, and remove the Run value, its Startup apps
    entry, and the setup marker under the supplied home directory."""
    for process_id, _ in list_processes(APPLICATION_NAME) + list_processes(NOTIFIER_NAME):
        end_process(process_id)
    delete_value(RUN_KEY, RUN_VALUE)
    delete_value(STARTUP_APPROVED_KEY, RUN_VALUE)
    setup_marker(home).unlink(missing_ok=True)


def require_consent_account(executable):
    """Stop unless this is an interactive Windows desktop with the WebView2 Runtime registered, the
    executable has SafeRM Notify beside it, SafeRM Notify has no Run value, no Startup apps entry, and
    no running process, and no SafeRM is running. A running SafeRM would receive the cases' launches,
    and the cleanup ends every SafeRM and SafeRM Notify process."""
    assert platform.system() == 'Windows', 'The packaged consent checks need Windows'
    require_desktop()
    assert read_runtime_state() != 'absent', 'The packaged consent checks need the WebView2 Runtime'
    assert executable.with_name(NOTIFIER_NAME).is_file(), f'No SafeRM Notify beside {executable}'
    assert read_value(RUN_KEY, RUN_VALUE) is None, 'Refusing to replace the Run value of SafeRM Notify'
    assert read_value(STARTUP_APPROVED_KEY, RUN_VALUE) is None, 'Refusing to replace the Startup apps entry of SafeRM Notify'
    assert not list_processes(NOTIFIER_NAME), f'SafeRM Notify is running: {list_processes(NOTIFIER_NAME)}'
    assert not list_processes(APPLICATION_NAME), f'SafeRM is running: {list_processes(APPLICATION_NAME)}'


def find_setup(release_dir, version):
    """Return the installer for this machine's architecture in the release directory of the supplied
    version."""
    architecture = {'AMD64': 'amd64', 'ARM64': 'arm64'}[platform.machine()]
    return release_dir / f'saferm_{version}_windows_{architecture}.exe'


def parse_version(version):
    """Return the numbers of the supplied MAJOR.MINOR.PATCH version, in order."""
    return tuple(int(version_part) for version_part in version.split('.'))


def find_signtool():
    """Return the newest SignTool of the Windows SDK for this machine's architecture."""
    architecture = {'AMD64': 'x64', 'ARM64': 'arm64'}[platform.machine()]
    sdk_bin = Path(os.environ['ProgramFiles(x86)']) / 'Windows Kits' / '10' / 'bin'
    newest_version, newest_signtool = (), None
    for signtool in sdk_bin.glob(f'10.*/{architecture}/signtool.exe'):
        sdk_version = tuple(int(version_part) for version_part in signtool.parts[-3].split('.'))
        if sdk_version > newest_version:
            newest_version, newest_signtool = sdk_version, signtool
    assert newest_signtool, f'No SignTool for {architecture} in {sdk_bin}'
    return newest_signtool


def start_menu_shortcut():
    """Return SafeRM's shortcut in the current user's Start menu."""
    return Path(os.environ['APPDATA']) / 'Microsoft' / 'Windows' / 'Start Menu' / 'Programs' / 'SafeRM.lnk'


def require_release_account(desktop):
    """Stop unless this Windows account has no SafeRM installation, setup marker, SafeRM configuration
    file, Run value for SafeRM Notify, go-toast default class, or running SafeRM Notify, and, for the
    desktop cases, unless it is on an interactive desktop with the WebView2 Runtime registered and no
    SafeRM running, which would receive the cases' launches."""
    assert platform.system() == 'Windows', 'The installed release checks need Windows'
    if desktop:
        require_desktop()
        assert read_runtime_state() != 'absent', 'The desktop cases need the WebView2 Runtime'
        assert not list_processes(APPLICATION_NAME), f'SafeRM is running: {list_processes(APPLICATION_NAME)}'
    assert not key_exists(INSTALLED_APPS_KEY) and not key_exists(PRODUCT_KEY), 'Refusing to replace an existing SafeRM installation'
    for data_file in [setup_marker(Path.home()), CONFIGURATION_FILE, PRESERVATION_FILE]:
        assert not data_file.exists(), f'Refusing to replace {data_file}'
    assert read_value(RUN_KEY, RUN_VALUE) is None, 'Refusing to replace the Run value of SafeRM Notify'
    assert not key_exists(f'{CLASSES_KEY}\\{TOAST_CLASS}'), "Refusing to replace go-toast's default class"
    assert not list_processes(NOTIFIER_NAME), f'SafeRM Notify is running: {list_processes(NOTIFIER_NAME)}'


def prepare_account(work_dir):
    """Add the preservation file to SafeRM's data directory, the unrelated class registration, and the
    unrelated user PATH directory in the supplied work directory. Return the user's PATH value from
    before the change, or None when the user had none."""
    import winreg
    DATA_DIR.mkdir(exist_ok=True)
    PRESERVATION_FILE.write_text('SafeRM data must survive uninstall.\n', encoding='utf-8')
    write_value(UNRELATED_CLASS_SERVER, '', winreg.REG_SZ, f'"{work_dir / "Unrelated Program" / "program.exe"}" %1')
    unrelated_directory = work_dir / UNRELATED_DIRECTORY_NAME
    unrelated_directory.mkdir(parents=True)
    original_user_path = read_value(USER_ENVIRONMENT_KEY, 'Path')
    user_path_type = winreg.REG_EXPAND_SZ if original_user_path is None else read_user_path_type()
    write_value(USER_ENVIRONMENT_KEY, 'Path', user_path_type, ';'.join(filter(None, [original_user_path, str(unrelated_directory)])))
    return original_user_path


def restore_account(original_user_path):
    """Uninstall any SafeRM installation, remove the unrelated class registration, go-toast's default
    class, and the preservation file, and restore the supplied user PATH value, or remove the user's PATH
    for None."""
    import winreg
    if key_exists(INSTALLED_APPS_KEY):
        uninstall()
    # The account had no go-toast default class before the cases, as require_release_account requires.
    for key_path in [UNRELATED_CLASS_SERVER, UNRELATED_CLASS_SERVER.rsplit('\\', 1)[0], TOAST_CLASS_SERVER, TOAST_CLASS_SERVER.rsplit('\\', 1)[0]]:
        try:
            winreg.DeleteKeyEx(winreg.HKEY_CURRENT_USER, key_path, winreg.KEY_WOW64_64KEY)
        except FileNotFoundError:
            pass
    if original_user_path is None:
        delete_value(USER_ENVIRONMENT_KEY, 'Path')
    else:
        write_value(USER_ENVIRONMENT_KEY, 'Path', read_user_path_type(), original_user_path)
    PRESERVATION_FILE.unlink(missing_ok=True)


def install(setup, install_dir):
    """Run the supplied installer with /S into the supplied installation directory and require its
    success."""
    # Setup reads /D= as the rest of its command line, so the directory is not quoted.
    setup_result = subprocess.run(f'"{setup}" /S /D={install_dir}', timeout=SETUP_SECONDS)
    assert setup_result.returncode == 0, f'Setup exited with {setup_result.returncode}'


def run_cli(install_dir, *arguments):
    """Run the CLI in the installation directory with the supplied arguments and --json, require exit
    status 0, and return the first action of its result, or the whole result when it lists none."""
    cli_result = subprocess.run([install_dir / CLI_NAME, *arguments[:1], '--json', *arguments[1:]], capture_output=True, text=True, timeout=EFFECT_SECONDS)
    assert cli_result.returncode == 0, cli_result.stdout + cli_result.stderr
    cli_output = json.loads(cli_result.stdout)
    return cli_output['actions'][0] if 'actions' in cli_output else cli_output


def run_registered_uninstall():
    """Run the uninstall command that Installed apps records, with /S, and wait until it and the
    uninstaller that it starts have exited. The command copies itself to the temporary directory,
    starts that copy, which performs the removal, and exits. Require the command's success, and return
    the copy's exit status."""
    uninstall_tree = ProcessTree(read_value(INSTALLED_APPS_KEY, 'UninstallString') + ' /S', dict(os.environ))
    accounting = (wintypes.DWORD * 12)()
    deadline = time.monotonic() + SETUP_SECONDS
    try:
        while True:
            # 1 selects JOBOBJECT_BASIC_ACCOUNTING_INFORMATION, whose tenth and eleventh 32-bit fields count
            # the processes that the job has held and the processes that it holds now. The recording
            # thread can still be opening a process after the process has exited.
            assert uninstall_tree.kernel32.QueryInformationJobObject(uninstall_tree.job, 1, accounting, ctypes.sizeof(accounting), None), ctypes.WinError(ctypes.get_last_error())
            if not accounting[10] and len(uninstall_tree.process_handles) == accounting[9]:
                break
            sleep_before_deadline(deadline, f'The uninstaller did not exit, or the job did not report each process: {accounting[10]} still run, '
                                            f'and {len(uninstall_tree.process_handles)} of {accounting[9]} were recorded')
        exit_records = [read_exit_record(uninstall_tree.ntdll, process_handle) for process_handle in uninstall_tree.process_handles if process_handle]
        removal_statuses = [exit_status for exit_status, parent_id in exit_records if parent_id == uninstall_tree.root.pid]
    finally:
        command_status = uninstall_tree.close()
    assert command_status == 0, f'The uninstall command exited with {command_status}'
    assert len(removal_statuses) == 1, f'The uninstall command started {len(removal_statuses)} recorded processes'
    return removal_statuses[0]


def uninstall():
    """Run the registered uninstall command as run_registered_uninstall does, and require that the
    uninstaller that it starts exits with status 0."""
    removal_status = run_registered_uninstall()
    assert removal_status == 0, f'The uninstaller exited with {removal_status}'


def read_exit_record(ntdll, process_handle):
    """Return the exit status of the exited process that the supplied handle opens, and the process ID
    of the process that started it."""
    # 0 selects PROCESS_BASIC_INFORMATION: the exit status, the address of the process environment block,
    # the affinity mask, the base priority, the process ID, and the parent's process ID, each in a field
    # of a pointer's size.
    basic_information = (ctypes.c_ssize_t * 6)()
    query_status = ntdll.NtQueryInformationProcess(process_handle, 0, basic_information, ctypes.sizeof(basic_information), None)
    assert query_status == 0, f'NtQueryInformationProcess failed with {query_status & 0xFFFFFFFF:#x}'
    return basic_information[0] & 0xFFFFFFFF, basic_information[5]


def read_version_resource(executable):
    """Return the product name, company name, product version, file version, and numeric product version
    in the version resource of the executable."""
    version_script = ("$info = (Get-Item -LiteralPath $env:SAFERM_TEST_FILE).VersionInfo; [pscustomobject]@{"
                      "ProductName = $info.ProductName; CompanyName = $info.CompanyName; ProductVersion = $info.ProductVersion; "
                      "FileVersion = $info.FileVersion; NumericVersion = '{0}.{1}.{2}.{3}' -f $info.ProductMajorPart, $info.ProductMinorPart, "
                      "$info.ProductBuildPart, $info.ProductPrivatePart} | ConvertTo-Json")
    version_result = subprocess.run(['powershell', '-NoProfile', '-NonInteractive', '-Command', version_script], env=dict(os.environ, SAFERM_TEST_FILE=str(executable)),
                                    capture_output=True, text=True, timeout=120, check=True)
    return json.loads(version_result.stdout)


def check_signature(signtool, signed_file):
    """Require SignTool to accept the file's signatures and to report the signer and a timestamp."""
    verification = subprocess.run([signtool, 'verify', '/pa', '/all', '/v', '/tw', signed_file], capture_output=True, text=True, timeout=300)
    assert verification.returncode == 0, f'SignTool rejected {signed_file}: {verification.stdout}{verification.stderr}'
    assert f'Issued to: {SIGNER}' in verification.stdout, f'{signed_file} is not signed by {SIGNER}: {verification.stdout}'
    assert 'The signature is timestamped' in verification.stdout, f'{signed_file} has no timestamp: {verification.stdout}'


def check_removed(install_dir, when):
    """Require that the uninstall removed the installation in the supplied directory, its keys, its
    shortcut, its PATH directory, the Run value, and the setup marker, and left the unrelated
    registrations and SafeRM's data directory."""
    assert not install_dir.exists(), f'{when}: the uninstall left {list(install_dir.iterdir())}'
    assert not key_exists(INSTALLED_APPS_KEY) and not key_exists(PRODUCT_KEY), f'{when}: the uninstall left SafeRM keys'
    assert not start_menu_shortcut().exists(), f'{when}: the uninstall left the shortcut'
    user_path = read_user_path()
    assert not any(same_path(directory, install_dir) for directory in user_path), f'{when}: the uninstall left the PATH directory'
    assert any(same_path(directory, install_dir.parent / UNRELATED_DIRECTORY_NAME) for directory in user_path), f'{when}: the uninstall removed an unrelated PATH directory'
    assert read_value(UNRELATED_CLASS_SERVER, '') is not None, f'{when}: the uninstall removed an unrelated class'
    assert read_value(RUN_KEY, RUN_VALUE) is None, f'{when}: the uninstall left the Run value'
    assert not setup_marker(Path.home()).exists(), f'{when}: the uninstall left the setup marker'
    assert PRESERVATION_FILE.is_file(), f'{when}: the uninstall removed SafeRM data'


if __name__ == '__main__':
    argument_parser = argparse.ArgumentParser(description=__doc__)
    argument_parser.add_argument('release_dir', nargs='?', type=Path)
    argument_parser.add_argument('version', nargs='?')
    argument_parser.add_argument('work_dir', nargs='?', type=Path)
    argument_parser.add_argument('--previous-release-dir', type=Path)
    argument_parser.add_argument('--previous-version')
    check_selection = argument_parser.add_mutually_exclusive_group()
    check_selection.add_argument('--webview2', choices=['absent', 'user', 'machine'], help='run the WebView2 Runtime checks for no runtime or for a runtime registered in that one place')
    check_selection.add_argument('--installed-release', action='store_true', help="run the installed release checks, with the release's Windows installer run directly")
    check_selection.add_argument('--notify-consent', type=Path, metavar='EXE', help='run the packaged consent checks against this installed saferm-app.exe')
    check_selection.add_argument('--uninstaller-signing-failure', type=Path, metavar='DIRECTORY',
                                 help='compile the installer from the programs in this directory with a failing uninstaller signing command')
    argument_parser.add_argument('--signatures', choices=['verify', 'skip'], help='with --installed-release, verify the signatures of setup and the installed programs, or skip them')
    argument_parser.add_argument('--desktop', action='store_true', help='with --installed-release, also run the checks that need the desktop and the WebView2 Runtime')
    argument_parser.add_argument('--earlier-candidate-dir', type=Path, help='with --desktop, directory that holds the Windows installer of a candidate under a lower version, for the upgrade over No')
    argument_parser.add_argument('--earlier-candidate-version', help='with --desktop, version of that candidate, lower than the release version')
    argument_parser.add_argument('--development-app', type=Path, metavar='EXE', help='with --notify-consent, also launch this development build')
    arguments = argument_parser.parse_args()
    if arguments.development_app and not arguments.notify_consent:
        argument_parser.error('--development-app needs --notify-consent')
    if (arguments.signatures or arguments.desktop) and not arguments.installed_release:
        argument_parser.error('--signatures and --desktop need --installed-release')
    if arguments.notify_consent:
        check_notify_consent(arguments.notify_consent.resolve(), arguments.development_app and arguments.development_app.resolve())
    elif arguments.uninstaller_signing_failure:
        check_signing_failure(arguments.uninstaller_signing_failure.resolve())
    else:
        if not (arguments.release_dir and arguments.version and arguments.work_dir):
            argument_parser.error('These checks need a release directory, a version, and a new work directory')
        if bool(arguments.previous_release_dir) != bool(arguments.previous_version):
            argument_parser.error('Previous release directory and version must be supplied together')
        if arguments.installed_release and not arguments.signatures:
            argument_parser.error('--installed-release needs --signatures verify or --signatures skip')
        if bool(arguments.earlier_candidate_dir) != bool(arguments.earlier_candidate_version):
            argument_parser.error('The directory and version of the candidate under a lower version must be supplied together')
        if arguments.earlier_candidate_dir and not arguments.desktop:
            argument_parser.error('--earlier-candidate-dir and --earlier-candidate-version need --desktop')
        if arguments.earlier_candidate_version and parse_version(arguments.earlier_candidate_version) >= parse_version(arguments.version):
            argument_parser.error('The earlier build of the candidate needs a lower version than the release')
        arguments.work_dir.mkdir(parents=True, exist_ok=False)
        if arguments.webview2 == 'absent':
            check_absent_runtime(arguments.release_dir.resolve(), arguments.version)
        elif arguments.webview2:
            check_installed_runtime(arguments.release_dir.resolve(), arguments.version, arguments.work_dir.resolve(), arguments.webview2)
        elif arguments.installed_release:
            check_release(arguments.release_dir.resolve(), arguments.version, arguments.work_dir.resolve(), arguments.signatures, arguments.desktop,
                          arguments.earlier_candidate_dir and arguments.earlier_candidate_dir.resolve(), arguments.earlier_candidate_version,
                          arguments.previous_release_dir and arguments.previous_release_dir.resolve(), arguments.previous_version)
        else:
            run_cases(arguments.release_dir.resolve(), arguments.version, arguments.work_dir.resolve(), arguments.previous_release_dir, arguments.previous_version)
