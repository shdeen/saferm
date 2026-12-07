#!/usr/bin/env python3
"""Run the permanent checks for signing preparation and reuse of compiled binaries.

Supply the native build directory and a new work directory. The checks verify
that preparation produces no installers and that packaging preserves each executable.

With `--release-builds DIRECTORY`, build SafeRM through the Taskfile into that new directory
instead, with release versions of 2 and higher and once without a release version. The checks
verify that each built CLI reports the version that its build received.
"""
import argparse
import hashlib
import json
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import zipfile

# Checkout that holds the Taskfile and the release script.
REPOSITORY = Path(__file__).resolve().parent.parent
# Release versions that the release script accepts and that Go's build information cannot carry for
# SafeRM's module path, which has no major version suffix: a version 2 and a calendar-style version.
RELEASE_BUILD_VERSIONS = ('2.0.0', '26.12.6')


def check_packaging(binary_directory, work_directory):
    """Check the host packaging tasks using copies of the supplied executables.

    The tasks write to a new work directory. Verify the expected archives and
    installers, compare the executable checksums before and after packaging, and
    print a confirmation on success.
    """
    operating_system = platform.system().lower()
    architecture = {'arm64': 'arm64', 'aarch64': 'arm64', 'x86_64': 'amd64', 'amd64': 'amd64'}[platform.machine().lower()]
    executable_extension = '.exe' if operating_system == 'windows' else ''
    work_directory.mkdir(parents=True, exist_ok=False)
    binary_hashes = {}
    for executable_name in ['saferm', 'saferm-app', 'saferm-notify']:
        executable_filename = executable_name + executable_extension
        shutil.copy2(binary_directory / executable_filename, work_directory / executable_filename)
        binary_hashes[executable_filename] = hashlib.sha256((work_directory / executable_filename).read_bytes()).hexdigest()
    run_task(work_directory, 'package:prepare', 'VERSION=0.1.1')
    assert not list(work_directory.glob('*.dmg'))
    assert not list(work_directory.glob('*-setup.exe'))
    assert not list(work_directory.glob('*.zip'))
    assert not list(work_directory.glob('*.deb'))
    assert not list(work_directory.glob('*.rpm'))
    if operating_system == 'darwin':
        import plistlib
        application_bundle = work_directory / 'SafeRM.app'
        for application_path in [application_bundle, application_bundle / 'Contents/Library/LoginItems/SafeRM Notify.app']:
            with (application_path / 'Contents/Info.plist').open('rb') as plist_file:
                assert plistlib.load(plist_file)['CFBundleShortVersionString'] == '0.1.1'
    if operating_system in ['darwin', 'windows']:
        run_task(work_directory, 'package:binaries', 'VERSION=0.1.1')
        archive_path = work_directory / f'saferm-app-{operating_system}-{architecture}.zip'
        with zipfile.ZipFile(archive_path) as binary_archive:
            assert binary_archive.testzip() is None
            assert any(archive_filename.endswith('/saferm') or archive_filename == 'saferm.exe' for archive_filename in binary_archive.namelist())
        assert not list(work_directory.glob('*.dmg'))
        assert not list(work_directory.glob('*-setup.exe'))
    run_task(work_directory, 'package:archive', 'VERSION=0.1.1')
    package_names = {'darwin': ['SafeRM.dmg'], 'windows': [f'saferm-app-windows-{architecture}-setup.exe'],
                     'linux': [f'saferm-app-linux-{architecture}.deb', f'saferm-app-linux-{architecture}.rpm']}[operating_system]
    for package_filename in package_names:
        assert (work_directory / package_filename).stat().st_size > 0, package_filename
    for executable_filename, binary_digest in binary_hashes.items():
        assert hashlib.sha256((work_directory / executable_filename).read_bytes()).hexdigest() == binary_digest
    print('PASS: signing preparation creates no installer; packaging preserves the compiled binaries')


def check_release_builds(work_dir):
    """The release script accepts each version in RELEASE_BUILD_VERSIONS. The Taskfile's build task run
    with that version as RELEASE_VERSION, as the release workflow runs it, builds a CLI that reports
    exactly that version. The package task run with the first version as VERSION, as a developer
    packages SafeRM, packages a CLI that reports that version. The build task run without RELEASE_VERSION
    builds a CLI that reports the main module's version in its own Go build information. Each build goes
    into its own folder of the supplied work directory, and the version that each CLI reports is printed
    before any mismatch stops the check."""
    # Each build's name, mapped to the CLI that it made and the version that this CLI must report.
    required_versions = {}
    for release_version in RELEASE_BUILD_VERSIONS:
        validation = subprocess.run([sys.executable, REPOSITORY / 'scripts' / 'release.py', 'version', f'v{release_version}'], capture_output=True, text=True)
        assert validation.returncode == 0 and validation.stdout.strip() == release_version, validation.stdout + validation.stderr
        build_dir = work_dir / f'build-{release_version}'
        run_task(build_dir, 'build', f'RELEASE_VERSION={release_version}')
        required_versions[f'build task with RELEASE_VERSION={release_version}'] = (built_cli(build_dir), release_version)
    package_version = RELEASE_BUILD_VERSIONS[0]
    package_dir = work_dir / f'package-{package_version}'
    run_task(package_dir, 'package', f'VERSION={package_version}')
    required_versions[f'package task with VERSION={package_version}'] = (packaged_cli(package_dir), package_version)
    development_dir = work_dir / 'development'
    run_task(development_dir, 'build')
    required_versions['build task without RELEASE_VERSION'] = (built_cli(development_dir), read_module_version(built_cli(development_dir)))
    mismatches = []
    for build_name, (cli_path, required_version) in required_versions.items():
        reported_version = read_cli_version(cli_path)
        print(f'{build_name}: {cli_path} reports {reported_version}, and must report {required_version}', flush=True)
        if reported_version != required_version:
            mismatches.append(build_name)
    assert not mismatches, f'These builds made a CLI that reports another version: {", ".join(mismatches)}'
    print('PASS release builds: the CLI reports each release version that the build or package task received, '
          'and without a release version, the version in its Go build information', flush=True)


def run_task(build_dir, task_name, *task_variables):
    """Run the named task of SafeRM's Taskfile with the version of wails3 that go.mod requires, with the
    programs built into the supplied directory and the supplied task variables, and require its
    success."""
    wails_version = subprocess.check_output(['go', 'list', '-m', '-f', '{{.Version}}', 'github.com/wailsapp/wails/v3'], cwd=REPOSITORY, text=True).strip()
    subprocess.run(['go', 'run', 'github.com/wailsapp/wails/v3/cmd/wails3@' + wails_version, 'task', task_name, f'BUILD_DIR={build_dir}', *task_variables],
                   cwd=REPOSITORY, check=True)


def built_cli(build_dir):
    """Return the path of the CLI that the Taskfile's build task builds into the supplied directory."""
    return build_dir / ('saferm.exe' if platform.system() == 'Windows' else 'saferm')


def packaged_cli(build_dir):
    """Return the path of the CLI that the Taskfile's package task packages in the supplied directory:
    inside the application bundle on macOS, and on other systems the built CLI, which the installer or
    the Linux packages take from that directory."""
    if platform.system() == 'Darwin':
        return build_dir / 'SafeRM.app' / 'Contents' / 'MacOS' / 'saferm'
    return built_cli(build_dir)


def read_cli_version(cli_path):
    """Return the version that the CLI at the supplied path reports."""
    return json.loads(subprocess.check_output([cli_path, 'version', '--json']))['version']


def read_module_version(executable):
    """Return the main module's version in the Go build information of the executable, without its
    leading v."""
    build_information = subprocess.check_output(['go', 'version', '-m', executable], text=True)
    module_fields = next(fields for fields in map(str.split, build_information.splitlines()) if fields[:1] == ['mod'])
    return module_fields[2].removeprefix('v')


if __name__ == '__main__':
    argument_parser = argparse.ArgumentParser(description=__doc__)
    argument_parser.add_argument('binary_directory', nargs='?', type=Path)
    argument_parser.add_argument('work_directory', nargs='?', type=Path)
    argument_parser.add_argument('--release-builds', type=Path, metavar='DIRECTORY',
                                 help='build SafeRM through the Taskfile with release versions of 2 and higher, and without one, into this new directory')
    arguments = argument_parser.parse_args()
    if arguments.release_builds:
        arguments.release_builds.mkdir(parents=True, exist_ok=False)
        check_release_builds(arguments.release_builds.resolve())
    elif arguments.binary_directory and arguments.work_directory:
        check_packaging(arguments.binary_directory.resolve(), arguments.work_directory.resolve())
    else:
        argument_parser.error('Supply a binary directory and a new work directory, or --release-builds')
