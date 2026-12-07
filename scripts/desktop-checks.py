#!/usr/bin/env python3
"""Run the permanent desktop checks against the SafeRM frontend and its Go services.

- History order, pagination, filters, action details, and selection of an action at launch.
- Approval, denial, restore, purge, cleanup, and consent to replace a protected occupant.
- Linked and failed decisions at launch, history recording failures, and errors from
  Settings and Help.
- Configuration reset, retention, list limits, notifications, version, and the documentation URL.
- The layout of history, paths, sidebar controls, and creation forms, along with keyboard
  focus, dialog colors, and the bundled font license.

Each case uses the CLI to prepare or inspect records in its own test home and a browser
to operate the desktop app over HTTP. The caller retains the supplied test directory.
With Python 3.11 or newer, `wails3 task test:desktop` builds the CLI and server-mode
app, installs Playwright and Chromium, and runs these checks.

Usage: desktop-checks.py <server-mode saferm-app> <saferm> <new test directory> <document>
"""
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import socket
import sqlite3
import subprocess
import sys
import time
import tomllib
import urllib.error
import urllib.request

from playwright.sync_api import expect, sync_playwright

# Checkout containing the frontend labels, CLI messages, and bundled font license.
REPOSITORY = Path(__file__).resolve().parents[1]
# Address that Learn More must pass to the system opener.
DOCUMENTATION_ADDRESS = 'https://saferm.app/docs'

# Shared helpers from the CLI checks.
# - cli_checks_spec locates the CLI checks beside this script.
# - cli_baseline provides occupant contents, restore messages, and notification checks.
cli_checks_spec = importlib.util.spec_from_file_location('cli_baseline', Path(__file__).with_name('cli-checks.py'))
cli_baseline = importlib.util.module_from_spec(cli_checks_spec)
cli_checks_spec.loader.exec_module(cli_baseline)


class Desktop:
    """Share the app and CLI executables, source document, browser, and display labels across desktop
    checks."""

    def __init__(self, application, command, directory, document, browser):
        """Create the test directory and store the resolved executable and document paths, browser,
        and application messages."""
        self.application = str(Path(application).resolve(strict=True))
        self.command = str(Path(command).resolve(strict=True))
        self.directory = Path(directory).resolve()
        self.directory.mkdir(parents=True, exist_ok=False)
        self.document = Path(document).resolve(strict=True)
        self.browser = browser
        self.labels = json.loads((REPOSITORY / 'frontend' / 'src' / 'shared' / 'appstrings.json').read_text())
        self.catalog = tomllib.loads((REPOSITORY / 'internal' / 'appstrings' / 'app-strings.toml').read_text())

    def make_home(self, name):
        """Create and return a named test home under the desktop test directory."""
        return Home(self, name)


class Home:
    """Manage the app process and browser pages for one test home."""

    def __init__(self, desktop, name):
        """Create the named home under the desktop test directory and prepare its process environment."""
        self.desktop = desktop
        self.directory = desktop.directory / name
        self.directory.mkdir()
        self.environment = dict(os.environ, HOME=str(self.directory), USERPROFILE=str(self.directory))
        self.process = None
        self.address = None
        self.pages = []

    def __enter__(self):
        """Return this test home for use inside the context."""
        return self

    def __exit__(self, *_exception):
        """Close this home's browser pages and stop its app process when the context ends."""
        self.close()

    def close(self):
        """Close the pages and stop the app, so that the home can be opened again."""
        for page in self.pages:
            page.close()
        self.pages = []
        if self.process:
            self.process.terminate()
            self.process.wait(timeout=10)
            self.process = None

    def run_saferm(self, *arguments, answer='', exit_code=0):
        """Run a JSON command in this home with the supplied answer and check its exit code. Return
        the decoded output, the action for a result containing only one action, or None for empty
        output."""
        process = subprocess.run([self.desktop.command, arguments[0], '--json', *arguments[1:]],
                                 env=self.environment, input=answer, capture_output=True, text=True, timeout=10)
        assert process.returncode == exit_code, (arguments, process.returncode, process.stdout, process.stderr)
        if not process.stdout.strip():
            return None
        printed_result = json.loads(process.stdout)
        if isinstance(printed_result, dict) and list(printed_result) == ['actions'] and len(printed_result['actions']) == 1:
            return printed_result['actions'][0]
        return printed_result

    def view(self, action_id):
        """Return the action that the CLI reads from this home's history for the given ID."""
        return self.run_saferm('view', str(action_id))

    def copy_document(self, name):
        """Copy the shared document to the named path under this home, create its parents, and return
        the copy's path."""
        source = self.directory / name
        source.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(self.desktop.document, source)
        return source

    def configure(self, review, extra_settings=''):
        """Write the supplied review patterns, the home's trash path, and any extra settings to its
        configuration file."""
        settings_directory = self.directory / '.saferm'
        settings_directory.mkdir(exist_ok=True)
        (settings_directory / 'config.toml').write_text(
            'trash-path = ' + json.dumps(str(self.directory / 'trash')) + '\n'
            + 'require-review = ' + json.dumps([str(pattern) for pattern in review]) + '\n' + extra_settings)

    def find_trash_item(self, action):
        """Return the path under this home's test trash directory for the action's trash ID."""
        return self.directory / 'trash' / action['trashID']

    def open(self, *launch_arguments):
        """Launch the app in this home with the supplied arguments and send its output to the home
        log. Open and track a browser page, then return it once the refresh control is visible."""
        with socket.socket() as free_port:
            free_port.bind(('127.0.0.1', 0))
            port = free_port.getsockname()[1]
        self.address = 'http://127.0.0.1:' + str(port) + '/'
        environment = dict(self.environment, WAILS_SERVER_HOST='127.0.0.1', WAILS_SERVER_PORT=str(port))
        log_file = (self.directory / 'saferm-app.log').open('w')
        self.process = subprocess.Popen([self.desktop.application, *launch_arguments], env=environment, stdout=log_file, stderr=log_file)
        wait_for_frontend(self.address)
        page = self.desktop.browser.new_page()
        self.pages.append(page)
        page.goto(self.address)
        expect(page.get_by_role('button', name=self.desktop.labels['refresh'], exact=True)).to_be_visible()
        return page


def poll(seconds=10):
    """Yield until the time limit expires, pausing briefly between attempts."""
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        yield
        time.sleep(0.05)


def wait_for_frontend(address):
    """Request the supplied address until the app responds with HTTP 200 or the wait times out."""
    for _attempt in poll():
        try:
            with urllib.request.urlopen(address, timeout=1) as response:
                if response.status == 200:
                    return
        except (urllib.error.URLError, ConnectionError):
            pass
    raise AssertionError('the app never served its frontend at ' + address)


def wait_for_status(home, action_id, status):
    """Wait until history holds the record with the status, and return the record."""
    for _attempt in poll():
        action = home.view(action_id)
        if action['status'] == status:
            return action
    raise AssertionError(('record never reached status', action_id, status, home.view(action_id)))


def wait_for_listed(home, action_ids):
    """Wait until the CLI lists exactly the supplied action IDs in order, or fail on timeout."""
    for _attempt in poll():
        if [action['id'] for action in home.run_saferm('list')] == action_ids:
            return
    raise AssertionError(('history never held exactly', action_ids, home.run_saferm('list')))


def wait_for_setting(home, setting_name, value):
    """Wait until the CLI reports the supplied value for the named setting, or fail on timeout."""
    for _attempt in poll():
        if home.run_saferm('config')[setting_name] == value:
            return
    raise AssertionError(('setting never saved', setting_name, value, home.run_saferm('config')))


def wait_for_file_text(file_path, text):
    """Wait for the file at the supplied path to contain exactly the given text, or fail on timeout."""
    for _attempt in poll():
        if file_path.read_text() == text:
            return
    raise AssertionError(('file never held the text', str(file_path), file_path.read_text()))


def format_text(template, **values):
    """Return the template text with named placeholders replaced by the supplied values."""
    for name, value in values.items():
        template = template.replace('{' + name + '}', str(value))
    return template


def find_row(page, labels, action_id):
    """Return the history table row locator whose first cell contains the given action ID."""
    return page.get_by_role('row').filter(has=page.locator('td:first-child:text-is("' + str(action_id) + '")'))


def list_shown_ids(page):
    """Return the numeric action IDs from the visible history table in display order."""
    first_cells = page.get_by_role('table').locator('tbody tr > td:first-child').all_inner_texts()
    return [int(cell_text) for cell_text in first_cells if cell_text.strip().isdigit()]


def list_order_and_pages(desktop):
    """Check the order and ranges of two history pages and verify that filtering by pending status
    resets the list to the matching page."""
    labels = desktop.labels
    with desktop.make_home('list-order') as home:
        home.configure([])
        for document_number in range(21):
            home.run_saferm('delete', str(home.copy_document('document-' + str(document_number))), 'Remove an obsolete document')
        protected_path = home.copy_document('protected-document')
        home.configure([protected_path])
        pending_action = home.run_saferm('delete', str(protected_path), 'Request a protected removal', exit_code=1)
        assert pending_action['status'] == 2 and pending_action['id'] == 22, pending_action
        page = home.open()
        expect(page.get_by_text(format_text(labels['range'], start=1, end=20, total=22))).to_be_visible()
        assert list_shown_ids(page) == [22] + list(range(21, 2, -1)), list_shown_ids(page)
        page.get_by_role('button', name='2', exact=True).click()
        expect(page.get_by_text(format_text(labels['range'], start=21, end=22, total=22))).to_be_visible()
        assert list_shown_ids(page) == [2, 1], list_shown_ids(page)
        page.get_by_role('textbox', name=labels['statusFilter']).click()
        page.get_by_role('option', name=labels['status']['pending']).click()
        expect(page.get_by_text(format_text(labels['range'], start=1, end=1, total=1))).to_be_visible()
        assert list_shown_ids(page) == [22], list_shown_ids(page)
    print('PASS: the list shows pending records first, then the newest, across pages, and filters by status')


def decisions_from_list(desktop):
    """Approve and deny pending deletes from the history list, then check the resulting files, trash,
    and displayed statuses."""
    labels = desktop.labels
    with desktop.make_home('decisions') as home:
        approved_source, denied_source = home.copy_document('approved-document'), home.copy_document('denied-document')
        home.configure([approved_source, denied_source])
        approved_action = home.run_saferm('delete', str(approved_source), 'Request the first removal', exit_code=1)
        denied_action = home.run_saferm('delete', str(denied_source), 'Request the second removal', exit_code=1)
        page = home.open()
        find_row(page, labels, approved_action['id']).get_by_role('button', name=labels['approve'], exact=True).click()
        wait_for_status(home, approved_action['id'], 1)
        assert not approved_source.exists()
        assert home.find_trash_item(approved_action).read_bytes() == desktop.document.read_bytes()
        expect(find_row(page, labels, approved_action['id']).get_by_text(labels['status']['completed'], exact=True)).to_be_visible()
        find_row(page, labels, denied_action['id']).get_by_role('button', name=labels['deny'], exact=True).click()
        wait_for_status(home, denied_action['id'], 3)
        assert denied_source.read_bytes() == desktop.document.read_bytes()
        assert not home.find_trash_item(denied_action).exists()
        expect(find_row(page, labels, denied_action['id']).get_by_text(labels['status']['denied'], exact=True)).to_be_visible()
    print('PASS: Approve carries out a pending delete and Deny leaves its file in place')


def restore_from_list(desktop):
    """Restore a deleted file from the history list and verify its contents at the original path and
    its displayed status."""
    labels = desktop.labels
    with desktop.make_home('restore') as home:
        home.configure([])
        source = home.copy_document('document')
        deleted_action = home.run_saferm('delete', str(source), 'Remove a document')
        assert not source.exists()
        page = home.open()
        find_row(page, labels, deleted_action['id']).get_by_role('button', name=labels['restore'], exact=True).click()
        page.get_by_role('dialog').get_by_role('button', name=labels['restore'], exact=True).click()
        wait_for_status(home, deleted_action['id'], 4)
        assert source.read_bytes() == desktop.document.read_bytes()
        expect(find_row(page, labels, deleted_action['id']).get_by_text(labels['status']['restored'], exact=True)).to_be_visible()
    print('PASS: Restore returns a deleted file to its free original path')


def purge_checked(desktop):
    """Confirm a purge from the toolbar and check that only the selected delete loses its trash item."""
    labels = desktop.labels
    with desktop.make_home('purge') as home:
        home.configure([])
        kept_action = home.run_saferm('delete', str(home.copy_document('kept-document')), 'Remove the first document')
        purged_action = home.run_saferm('delete', str(home.copy_document('purged-document')), 'Remove the second document')
        page = home.open()
        page.get_by_role('checkbox', name=format_text(labels['selectOperation'], id=purged_action['id'])).check()
        page.get_by_role('button', name=format_text(labels['purgeSelected'], count=1)).click()
        assert home.find_trash_item(purged_action).exists()
        page.get_by_role('dialog').get_by_role('button', name=labels['purge'], exact=True).click()
        wait_for_status(home, purged_action['id'], 5)
        assert not home.find_trash_item(purged_action).exists()
        assert home.view(kept_action['id'])['status'] == 1 and home.find_trash_item(kept_action).exists()
    print('PASS: permanent deletion asks first, then erases only the checked record from trash')


def history_cleanup(desktop):
    """Run history cleanup from the desktop and verify that it removes an eligible record while
    retaining the other action and its trash item."""
    labels = desktop.labels
    with desktop.make_home('cleanup') as home:
        home.configure([], 'retain-period = 0\n')
        restored_action = home.run_saferm('delete', str(home.copy_document('restored-document')), 'Remove a document')
        home.run_saferm('restore', str(restored_action['id']))
        kept_action = home.run_saferm('delete', str(home.copy_document('kept-document')), 'Remove another document')
        page = home.open()
        page.get_by_role('button', name=labels['maintenance'], exact=True).click()
        page.get_by_role('dialog').get_by_role('button', name=labels['cleanupSubmit'], exact=True).click()
        wait_for_listed(home, [kept_action['id']])
        assert home.find_trash_item(kept_action).exists()
    print('PASS: history cleanup removes an eligible record and no file')


def retention_and_reset(desktop):
    """Change the retention period in Settings, verify the review rule survives, and confirm that
    resetting writes the built-in settings document."""
    labels = desktop.labels
    with desktop.make_home('settings') as home:
        home.configure(['*.pem'])
        page = home.open()
        page.get_by_role('button', name=labels['settings'], exact=True).click()
        page.get_by_label(labels['retention']).fill('45')
        wait_for_setting(home, 'retainPeriod', 45)
        assert home.run_saferm('config')['requireReview'] == ['*.pem']
        page.get_by_role('button', name=labels['resetConfig'], exact=True).click()
        page.get_by_role('dialog', name=labels['confirmationTitle']).get_by_role('button', name=labels['confirm'], exact=True).click()
        built_in_document = subprocess.run([desktop.command, 'config', '--default'], env=home.environment, capture_output=True, text=True, check=True).stdout
        configuration_file = home.directory / '.saferm' / 'config.toml'
        wait_for_file_text(configuration_file, built_in_document)
    print('PASS: Settings saves the retention period, and a confirmed reset writes the built-in values')


def count_dialogs(page):
    """Return the number of dialogs that the page exposes to assistive technology."""
    return page.get_by_role('dialog').count()


def find_details_control(page, labels, action_id):
    """Return the locator for the details button labeled with the supplied action ID."""
    return page.get_by_role('button', name=labels['details'] + ' #' + str(action_id), exact=True)


def open_creation_form(page, labels, operation_type):
    """Start a new operation of the type from the sidebar, and return the form that opens."""
    sidebar = page.get_by_role('complementary')
    sidebar.get_by_role('button', name=labels['newOperation'], exact=True).click()
    sidebar.get_by_role('button', name=labels[{'delete': 'newDelete', 'move': 'newMove'}[operation_type]], exact=True).click()
    return page.get_by_role('dialog')


def fill_form(dialog, labels, source, reason, destination=None):
    """Fill the operation dialog with the source and reason, and fill the destination when supplied."""
    dialog.get_by_role('textbox', name=labels['source']).fill(str(source))
    if destination is not None:
        dialog.get_by_role('textbox', name=labels['destination']).fill(str(destination))
    dialog.get_by_role('textbox', name=labels['reason']).fill(reason)


def run_service(page, request):
    """Submit the request through the page's operation service and return its response."""
    return page.evaluate(
        "async request => (await import('/wails/runtime.js')).Call.ByName('main.OperationService.Run', request)", request)


def wait_for_record(home, action_id):
    """Wait until history holds a record with the ID, and return the record."""
    for _attempt in poll():
        for action in home.run_saferm('list'):
            if action['id'] == action_id:
                return action
    raise AssertionError(('record never appeared', action_id, home.run_saferm('list')))


def listen_for_notifications(home):
    """Open a local notification listener, write its address and token to the test home, and return
    the listening socket."""
    listener = socket.socket()
    listener.bind(('127.0.0.1', 0))
    listener.listen()
    endpoint = {'address': '127.0.0.1:' + str(listener.getsockname()[1]), 'token': 'test-token'}
    (home.directory / '.saferm' / 'notifications.json').write_text(json.dumps(endpoint))
    return listener


def history_rows(desktop):
    """Check the fields shown for moves and deletes, then expand individual records to verify their
    review rule or description."""
    labels = desktop.labels
    with desktop.make_home('history-rows') as home:
        home.configure([])
        attributed_action = home.run_saferm('delete', str(home.copy_document('attributed-document')), 'Remove an attributed document', '--requester', 'Agent')
        unattributed_action = home.run_saferm('delete', str(home.copy_document('unattributed-document')), 'Remove an unattributed document')
        source = home.copy_document('drafts/brief.txt')
        (home.directory / 'sent').mkdir()
        moved_action = home.run_saferm('move', str(source), str(home.directory / 'sent' / 'brief.txt'), 'File the brief', '--description', 'Agreed with the editor')
        protected_path = home.copy_document('protected-document')
        home.configure(['protected-*'])
        pending_action = home.run_saferm('delete', str(protected_path), 'Request a protected removal', exit_code=1)
        assert pending_action['reviewRule'] == 'protected-*', pending_action
        page = home.open()
        history_table = page.get_by_role('table')
        move_row = find_row(page, labels, moved_action['id'])
        expect(move_row.get_by_text('File the brief', exact=True)).to_be_visible()
        expect(move_row.get_by_text(labels['status']['completed'], exact=True)).to_be_visible()
        for shown_end in ('drafts/brief.txt', 'sent/brief.txt'):
            assert shown_end in move_row.inner_text(), (shown_end, move_row.inner_text())
        assert 'Agent' in find_row(page, labels, attributed_action['id']).inner_text()
        assert 'Agent' not in find_row(page, labels, unattributed_action['id']).inner_text()
        assert protected_path.name in find_row(page, labels, pending_action['id']).inner_text()
        expect(history_table.get_by_text('protected-*', exact=True)).to_have_count(0)
        find_details_control(page, labels, pending_action['id']).click()
        expect(history_table.get_by_text('protected-*', exact=True)).to_be_visible()
        find_details_control(page, labels, moved_action['id']).click()
        expect(history_table.get_by_text('Agreed with the editor', exact=True)).to_be_visible()
        expect(history_table.get_by_text('protected-*', exact=True)).to_have_count(0)
        assert home.find_trash_item(attributed_action).read_bytes() == desktop.document.read_bytes()
    print('PASS: history rows show the ID, both ends of a move, reason, status, and requester, and the list discloses the review rule and description')


def review_launch(desktop):
    """Launch the app with an action ID and check that it focuses the record on its page or names the
    missing ID in a dialog."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('review-launch') as home:
        home.configure([])
        for document_number in range(23):
            home.run_saferm('delete', str(home.copy_document('document-' + str(document_number))), 'Remove an obsolete document')
        page = home.open('--review', '2')
        expect(find_row(page, labels, 2)).to_be_focused()
        expect(page.get_by_text(format_text(labels['range'], start=21, end=23, total=23))).to_be_visible()
        expect(find_row(page, labels, 2).get_by_role('button', name=labels['restore'], exact=True)).to_be_visible()
        assert count_dialogs(page) == 0
    with desktop.make_home('review-missing') as home:
        home.configure([])
        home.run_saferm('delete', str(home.copy_document('document')), 'Remove a document')
        page = home.open('--review', '999')
        expect(page.get_by_role('dialog').get_by_text(format_text(labels['unavailableOperation'], id=999), exact=True)).to_be_visible()
        assert count_dialogs(page) == 1
        expect(page.get_by_text(format_text(labels['range'], start=1, end=1, total=1))).to_be_visible()
    print('PASS: a launch that names a record shows its page and focuses its row, and names a missing record')


def request_forms(desktop):
    """Submit and cancel desktop requests to check required fields, saved GUI requester details, file
    contents, and selection after the form closes."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('request-forms') as home:
        home.configure([])
        checked_action = home.run_saferm('delete', str(home.copy_document('checked-document')), 'Remove a document')
        deleted_source, moved_source, kept_source = home.copy_document('deleted-document'), home.copy_document('moved-document'), home.copy_document('kept-document')
        (home.directory / 'archive').mkdir()
        page = home.open()
        selection_box = page.get_by_role('checkbox', name=format_text(labels['selectOperation'], id=checked_action['id']))
        selection_box.check()

        delete_form = open_creation_form(page, labels, 'delete')
        expect(delete_form.get_by_role('textbox', name=labels['source'])).to_have_value('')
        expect(delete_form.get_by_role('textbox', name=labels['reason'])).to_have_value('')
        expect(delete_form.get_by_role('button', name=labels['deleteSubmit'], exact=True)).to_be_disabled()
        delete_form.get_by_role('textbox', name=labels['source']).fill(str(kept_source))
        delete_form.get_by_role('button', name=labels['cancel'], exact=True).click()
        expect(delete_form).to_have_count(0)
        assert kept_source.exists() and len(home.run_saferm('list')) == 1
        expect(selection_box).to_be_checked()

        open_creation_form(page, labels, 'delete')
        expect(delete_form.get_by_role('textbox', name=labels['source'])).to_have_value('')
        fill_form(delete_form, labels, deleted_source, 'Remove through the form')
        delete_form.get_by_role('button', name=labels['deleteSubmit'], exact=True).click()
        deleted_action = wait_for_record(home, checked_action['id'] + 1)
        assert (deleted_action['type'], deleted_action['status'], deleted_action['source'], deleted_action['reason'], deleted_action['requester']) == (
            'delete', 1, str(deleted_source), 'Remove through the form', 'GUI'), deleted_action
        assert 'description' not in deleted_action and not deleted_source.exists()
        assert home.find_trash_item(deleted_action).read_bytes() == desktop.document.read_bytes()
        expect(delete_form).to_have_count(0)
        expect(selection_box).to_be_checked()

        move_form = open_creation_form(page, labels, 'move')
        expect(move_form.get_by_role('textbox', name=labels['source'])).to_have_value('')
        fill_form(move_form, labels, moved_source, 'File through the form')
        expect(move_form.get_by_role('button', name=labels['moveSubmit'], exact=True)).to_be_disabled()
        move_form.get_by_role('textbox', name=labels['destination']).fill(str(home.directory / 'archive'))
        move_form.get_by_role('button', name=labels['moveSubmit'], exact=True).click()
        moved_action = wait_for_record(home, deleted_action['id'] + 1)
        assert (moved_action['type'], moved_action['status'], moved_action['destination'], moved_action['requester']) == (
            'move', 1, str(home.directory / 'archive' / 'moved-document'), 'GUI'), moved_action
        assert 'description' not in moved_action
        assert (home.directory / 'archive' / 'moved-document').read_bytes() == desktop.document.read_bytes()
        assert len(home.run_saferm('list')) == 3
    print('PASS: the delete form and the move form start blank, need their inputs, and record requests as GUI')


def move_replacement(desktop):
    """Submit a move to an occupied path, confirm its single prompt, and verify that the original
    occupant is recoverable."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('move-replacement') as home:
        home.configure([])
        source, occupant_path = home.copy_document('moving-document'), home.directory / 'occupied-document'
        occupant_path.write_bytes(cli_baseline.occupant_bytes())
        page = home.open()
        move_form = open_creation_form(page, labels, 'move')
        fill_form(move_form, labels, source, 'Replace the occupant', occupant_path)
        move_form.get_by_role('button', name=labels['moveSubmit'], exact=True).click()
        question_dialog = page.get_by_role('dialog', name=labels['confirmationTitle'])
        expect(question_dialog).to_be_visible()
        assert count_dialogs(page) == 1 and home.run_saferm('list') == []
        assert occupant_path.read_bytes() == cli_baseline.occupant_bytes() and source.exists()
        question_dialog.get_by_role('button', name=labels['confirm'], exact=True).click()
        moved_action = wait_for_record(home, 1)
        occupying_delete = wait_for_record(home, 2)
        assert (moved_action['status'], moved_action['blockerID'], occupying_delete['status']) == (1, 2, 1), (moved_action, occupying_delete)
        assert occupant_path.read_bytes() == desktop.document.read_bytes() and not source.exists()
        assert home.find_trash_item(occupying_delete).read_bytes() == cli_baseline.occupant_bytes()
        expect(question_dialog).to_have_count(0)
        assert count_dialogs(page) == 0
    print('PASS: a move to an occupied path asks once, and Yes replaces the occupant recoverably')


def restore_replacement(desktop):
    """Cancel and then confirm a restore over an occupant. Check the single prompt, file contents, and
    recovery of the replaced occupant."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('restore-replacement') as home:
        home.configure([])
        original_path = home.copy_document('original-document')
        deleted_action = home.run_saferm('delete', str(original_path), 'Remove the original')
        original_path.write_bytes(cli_baseline.occupant_bytes())
        page = home.open()
        find_row(page, labels, deleted_action['id']).get_by_role('button', name=labels['restore'], exact=True).click()
        page.get_by_role('dialog', name=labels['restoreTitle']).get_by_role('button', name=labels['restore'], exact=True).click()
        question_dialog = page.get_by_role('dialog', name=labels['confirmationTitle'])
        expect(question_dialog).to_be_visible()
        assert count_dialogs(page) == 1 and question_dialog.inner_text().count(str(original_path)) == 1
        question_dialog.get_by_role('button', name=labels['cancel'], exact=True).click()
        expect(question_dialog).to_have_count(0)
        assert original_path.read_bytes() == cli_baseline.occupant_bytes() and len(home.run_saferm('list')) == 1
        assert home.view(deleted_action['id'])['status'] == 1

        find_row(page, labels, deleted_action['id']).get_by_role('button', name=labels['restore'], exact=True).click()
        page.get_by_role('dialog', name=labels['restoreTitle']).get_by_role('button', name=labels['restore'], exact=True).click()
        question_dialog.get_by_role('button', name=labels['confirm'], exact=True).click()
        wait_for_status(home, deleted_action['id'], 4)
        occupying_delete = wait_for_record(home, deleted_action['id'] + 1)
        assert original_path.read_bytes() == desktop.document.read_bytes()
        assert home.find_trash_item(occupying_delete).read_bytes() == cli_baseline.occupant_bytes()
        assert count_dialogs(page) == 0
    print('PASS: a restore to an occupied path asks once with the path named once, and replaces only after Yes')


def restore_protected_occupant(desktop):
    """Restore over a protected occupant and check the notice, notification suppression, and the files
    after approval or denial of the pending delete."""
    # Kind: permanent.
    labels = desktop.labels
    for decision in ('approve', 'deny'):
        with desktop.make_home('restore-protected-' + decision) as home:
            home.configure([])
            original_path, other_source = home.copy_document('original-document'), home.copy_document('other-document')
            deleted_action = home.run_saferm('delete', str(original_path), 'Remove the original')
            original_path.write_bytes(cli_baseline.occupant_bytes())
            home.configure([original_path, other_source])
            listener = listen_for_notifications(home)
            page = home.open()
            find_row(page, labels, deleted_action['id']).get_by_role('button', name=labels['restore'], exact=True).click()
            page.get_by_role('dialog', name=labels['restoreTitle']).get_by_role('button', name=labels['restore'], exact=True).click()
            page.get_by_role('dialog', name=labels['confirmationTitle']).get_by_role('button', name=labels['confirm'], exact=True).click()
            pending_delete = wait_for_record(home, deleted_action['id'] + 1)
            notice_dialog = page.get_by_role('dialog', name=labels['requestPending'])
            expect(notice_dialog.get_by_text(cli_baseline.restore_pending_text(desktop, pending_delete), exact=True)).to_be_visible()
            assert count_dialogs(page) == 1 and pending_delete['status'] == 2
            assert original_path.read_bytes() == cli_baseline.occupant_bytes() and home.view(deleted_action['id'])['status'] == 1
            cli_baseline.assert_notifications(listener, [])
            notice_dialog.get_by_role('button', name=labels['close'], exact=True).click()

            delete_form = open_creation_form(page, labels, 'delete')
            fill_form(delete_form, labels, other_source, 'Request another protected removal')
            delete_form.get_by_role('button', name=labels['deleteSubmit'], exact=True).click()
            other_delete = wait_for_record(home, pending_delete['id'] + 1)
            cli_baseline.assert_notifications(listener, [other_delete['id']])

            find_row(page, labels, pending_delete['id']).get_by_role('button', name=labels[decision], exact=True).click()
            if decision == 'approve':
                wait_for_status(home, pending_delete['id'], 1)
                assert not original_path.exists() and home.view(deleted_action['id'])['status'] == 1
                assert home.find_trash_item(pending_delete).read_bytes() == cli_baseline.occupant_bytes()
                find_row(page, labels, deleted_action['id']).get_by_role('button', name=labels['restore'], exact=True).click()
                page.get_by_role('dialog', name=labels['restoreTitle']).get_by_role('button', name=labels['restore'], exact=True).click()
                wait_for_status(home, deleted_action['id'], 4)
                assert original_path.read_bytes() == desktop.document.read_bytes()
            else:
                wait_for_status(home, pending_delete['id'], 3)
                assert original_path.read_bytes() == cli_baseline.occupant_bytes() and home.view(deleted_action['id'])['status'] == 1
                expect(find_row(page, labels, deleted_action['id']).get_by_role('button', name=labels['restore'], exact=True)).to_be_visible()
            listener.close()
    print('PASS: a protected occupant gives one notice and no notification; approval frees the path for a separate restore, denial keeps the occupant')


def record_linked_pair(home, protects_source=False):
    """Create a move blocked by the pending delete of its occupant, optionally protecting the source
    as well. Return the source path, occupant path, move record, and delete record in that order."""
    source, occupant_path = home.copy_document('moving-document'), home.directory / 'occupied-document'
    occupant_path.write_bytes(cli_baseline.occupant_bytes())
    home.configure([occupant_path, source] if protects_source else [occupant_path])
    actions = home.run_saferm('move', str(source), str(occupant_path), 'Replace the occupant', '--force', exit_code=1)['actions']
    return source, occupant_path, actions[0], actions[1]


def linked_decision_launch(desktop):
    """Open the app with a linked decision and check confirmation, cancellation, an already decided
    blocker, and unreadable history."""
    # Kind: permanent.
    labels = desktop.labels
    for answer in ('confirm', 'cancel'):
        with desktop.make_home('linked-launch-' + answer) as home:
            source, occupant_path, moved_action, occupying_delete = record_linked_pair(home)
            question_text = (desktop.catalog['prompt']['blockedApprove'].replace('{{.MoveID}}', str(moved_action['id']))
                             .replace('{{.BlockerID}}', str(occupying_delete['id'])).replace('{{.Path}}', str(occupant_path)))
            # The launch carries what a real decision on the move returned, as SafeRM Notify hands it over.
            attempt = run_service(home.open(), {'Command': 'dispose', 'ID': str(moved_action['id']), 'Decision': 'approve'})
            assert attempt['outcome'] == 'confirmation' and attempt['result']['confirmation']['moveID'] == moved_action['id'], attempt
            home.close()
            page = home.open('--review', str(moved_action['id']), '--decision', 'approve', '--result', json.dumps(attempt['result']))
            question_dialog = page.get_by_role('dialog', name=labels['confirmationTitle'])
            expect(question_dialog.get_by_text(question_text, exact=True)).to_be_visible()
            assert count_dialogs(page) == 1
            assert home.view(moved_action['id'])['status'] == 2 and home.view(occupying_delete['id'])['status'] == 2
            question_dialog.get_by_role('button', name=labels[answer], exact=True).click()
            expect(question_dialog).to_have_count(0)
            if answer == 'confirm':
                wait_for_status(home, moved_action['id'], 1)
                assert home.view(occupying_delete['id'])['status'] == 1 and not source.exists()
                assert occupant_path.read_bytes() == desktop.document.read_bytes()
                assert home.find_trash_item(occupying_delete).read_bytes() == cli_baseline.occupant_bytes()
            else:
                assert home.view(moved_action['id'])['status'] == 2 and home.view(occupying_delete['id'])['status'] == 2
                assert occupant_path.read_bytes() == cli_baseline.occupant_bytes() and source.exists()
            assert count_dialogs(page) == 0
    with desktop.make_home('linked-launch-decided-blocker') as home:
        source, occupant_path, moved_action, occupying_delete = record_linked_pair(home, protects_source=True)
        attempt = run_service(home.open(), {'Command': 'dispose', 'ID': str(moved_action['id']), 'Decision': 'deny'})
        assert attempt['outcome'] == 'confirmation' and attempt['result']['confirmation']['blockerID'] == occupying_delete['id'], attempt
        home.close()
        # The occupying delete is approved elsewhere before the launch arrives; the move still waits for its own approval.
        home.run_saferm('dispose', str(occupying_delete['id']), 'approve')
        assert home.view(occupying_delete['id'])['status'] == 1 and home.view(moved_action['id'])['status'] == 2
        page = home.open('--review', str(moved_action['id']), '--decision', 'deny', '--result', json.dumps(attempt['result']))
        move_row = find_row(page, labels, moved_action['id'])
        expect(move_row).to_be_focused()
        expect(move_row.get_by_role('button', name=labels['deny'], exact=True)).to_be_visible()
        assert count_dialogs(page) == 0
        assert home.view(occupying_delete['id'])['status'] == 1 and home.view(moved_action['id'])['status'] == 2
        assert source.exists() and home.find_trash_item(occupying_delete).read_bytes() == cli_baseline.occupant_bytes()
    with desktop.make_home('linked-launch-unreadable') as home:
        source, occupant_path, moved_action, occupying_delete = record_linked_pair(home)
        attempt = run_service(home.open(), {'Command': 'dispose', 'ID': str(moved_action['id']), 'Decision': 'approve'})
        assert attempt['outcome'] == 'confirmation', attempt
        home.close()
        history_file = home.directory / '.saferm' / 'saferm.sqlite'
        history_file.chmod(0o000)
        page = home.open('--review', str(moved_action['id']), '--decision', 'approve', '--result', json.dumps(attempt['result']))
        message_dialog = page.get_by_role('dialog', name=labels['requestFailed'])
        expect(message_dialog.get_by_text(format_text(labels['unreadableOperation'], id=moved_action['id']), exact=True)).to_be_visible()
        expect(message_dialog.get_by_text(format_text(labels['decisionNotCarriedOut'], id=moved_action['id']), exact=True)).to_be_visible()
        expect(message_dialog.get_by_text(desktop.catalog['error']['databaseOpen'])).to_be_visible()
        assert count_dialogs(page) == 1
        history_file.chmod(0o600)
        assert home.view(moved_action['id'])['status'] == 2 and home.view(occupying_delete['id'])['status'] == 2
        assert occupant_path.read_bytes() == cli_baseline.occupant_bytes() and source.exists()
    print('PASS: a launch with a linked decision asks once; Yes decides both records once, Cancel leaves both pending, a decided blocker asks nothing, and an unreadable history names the record')


def failed_decision_launch(desktop):
    """Open a failed decision with a partial result and check that one dialog reports it without
    repeating the decision, including when the requested ID is missing."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('failed-launch') as home:
        source, occupant_path, moved_action, occupying_delete = record_linked_pair(home)
        # A real decision that fails after a recorded action: the occupant's delete is approved, and the waiting move has lost its source.
        source.unlink()
        attempt = run_service(home.open(), {'Command': 'dispose', 'ID': str(occupying_delete['id']), 'Decision': 'approve'})
        assert attempt['outcome'] == 'failed' and attempt['error'], attempt
        home.close()
        assert home.view(occupying_delete['id'])['status'] == 1 and home.view(moved_action['id'])['status'] == 2
        assert home.find_trash_item(occupying_delete).read_bytes() == cli_baseline.occupant_bytes() and not occupant_path.exists()
        result_lines = [format_text(labels['resultAction'], id=occupying_delete['id'], status=labels['status']['completed']),
                        format_text(labels['resultAction'], id=moved_action['id'], status=labels['status']['pending'])]
        for launch_id, extra_line in ((occupying_delete['id'], None), (999, format_text(labels['unavailableOperation'], id=999))):
            page = home.open('--review', str(launch_id), '--failure', attempt['error'], '--result', json.dumps(attempt['result']))
            message_dialog = page.get_by_role('dialog', name=labels['requestFailed'])
            expect(message_dialog.get_by_text(format_text(labels['decisionFailed'], id=launch_id), exact=True)).to_be_visible()
            expect(message_dialog.get_by_text(attempt['error'], exact=True)).to_be_visible()
            for result_line in result_lines:
                expect(message_dialog.get_by_text(result_line, exact=True)).to_be_visible()
            if extra_line:
                expect(message_dialog.get_by_text(extra_line, exact=True)).to_be_visible()
            assert count_dialogs(page) == 1
            assert home.view(occupying_delete['id'])['status'] == 1 and home.view(moved_action['id'])['status'] == 2
            assert home.find_trash_item(occupying_delete).read_bytes() == cli_baseline.occupant_bytes() and not occupant_path.exists()
            message_dialog.get_by_role('button', name=labels['close'], exact=True).click()
            expect(find_row(page, labels, moved_action['id']).get_by_role('button', name=labels['approve'], exact=True)).to_be_visible()
            home.close()
    print('PASS: a launch that reports a failed decision shows its ID, diagnostic, and partial result once and decides nothing')


def unrecorded_failures(desktop):
    """Reject a history insert during restore or move and check that the desktop reports the file's
    actual location and the recording failure."""
    # Kind: permanent.
    labels = desktop.labels
    unrecorded_line = format_text(labels['unrecordedAction'], status=labels['status']['completed'])
    with desktop.make_home('unrecorded-restore') as home:
        home.configure([])
        original_path = home.copy_document('original-document')
        deleted_action = home.run_saferm('delete', str(original_path), 'Remove the original')
        original_path.write_bytes(cli_baseline.occupant_bytes())
        with sqlite3.connect(home.directory / '.saferm' / 'saferm.sqlite') as history:
            history.execute("CREATE TRIGGER refuse_delete_record BEFORE INSERT ON deleted BEGIN SELECT RAISE(ABORT, 'recording refused'); END")
        page = home.open()
        find_row(page, labels, deleted_action['id']).get_by_role('button', name=labels['restore'], exact=True).click()
        page.get_by_role('dialog', name=labels['restoreTitle']).get_by_role('button', name=labels['restore'], exact=True).click()
        page.get_by_role('dialog', name=labels['confirmationTitle']).get_by_role('button', name=labels['confirm'], exact=True).click()
        message_dialog = page.get_by_role('dialog', name=labels['requestFailed'])
        expect(message_dialog.get_by_text(unrecorded_line, exact=True)).to_be_visible()
        expect(message_dialog.get_by_text(desktop.catalog['error']['databaseResult'])).to_be_visible()
        expect(message_dialog.get_by_text(str(original_path), exact=True)).to_be_visible()
        assert count_dialogs(page) == 1 and '#0' not in message_dialog.inner_text()
        trash_items = [trash_item for trash_item in (home.directory / 'trash').iterdir() if trash_item.name != deleted_action['trashID']]
        assert len(trash_items) == 1 and trash_items[0].read_bytes() == cli_baseline.occupant_bytes(), trash_items
        expect(message_dialog.get_by_text(trash_items[0].name, exact=True)).to_be_visible()
        expect(message_dialog.get_by_text(str(home.directory / 'trash'), exact=True)).to_be_visible()
        assert len(home.run_saferm('list')) == 1 and home.view(deleted_action['id'])['status'] == 1
    with desktop.make_home('unrecorded-move') as home:
        home.configure([])
        earlier_action = home.run_saferm('delete', str(home.copy_document('earlier-document')), 'Remove an earlier document')
        source, archive = home.copy_document('brief.md'), home.directory / 'archive'
        archive.mkdir()
        with sqlite3.connect(home.directory / '.saferm' / 'saferm.sqlite') as history:
            history.execute("CREATE TRIGGER refuse_move_record BEFORE INSERT ON moved BEGIN SELECT RAISE(ABORT, 'recording refused'); END")
        page = home.open()
        move_form = open_creation_form(page, labels, 'move')
        fill_form(move_form, labels, source, 'File the brief', archive)
        move_form.get_by_role('button', name=labels['moveSubmit'], exact=True).click()
        message_dialog = page.get_by_role('dialog', name=labels['requestFailed'])
        expect(message_dialog.get_by_text(unrecorded_line, exact=True)).to_be_visible()
        expect(message_dialog.get_by_text(str(source), exact=True)).to_be_visible()
        expect(message_dialog.get_by_text(str(archive / 'brief.md'), exact=True)).to_be_visible()
        assert count_dialogs(page) == 1 and '#0' not in message_dialog.inner_text()
        assert (archive / 'brief.md').read_bytes() == desktop.document.read_bytes() and not source.exists()
        assert [action['id'] for action in home.run_saferm('list')] == [earlier_action['id']]
    print('PASS: a restore and a move that could not be recorded show the failure and where the item is')


def reported_failures(desktop):
    """Check that a failed settings save remains visible after navigation and that a failed attempt to
    open the documentation produces one error dialog."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('reported-failures') as home:
        home.configure([])
        home.environment['PATH'] = str(home.directory)
        page = home.open()
        page.get_by_role('button', name=labels['settings'], exact=True).click()
        notification_setting = page.get_by_role('checkbox', name=labels['cliNoNotify'], exact=True)
        expect(notification_setting).not_to_be_checked()
        settings_file = home.directory / '.saferm' / 'config.toml'
        saved_settings = settings_file.read_text()
        settings_file.chmod(0o400)
        notification_setting.check()
        page.get_by_role('button', name=labels['operations'], exact=True).click()
        message_dialog = page.get_by_role('dialog', name=labels['requestFailed'])
        expect(message_dialog.get_by_text(desktop.catalog['error']['configWrite'])).to_be_visible()
        assert count_dialogs(page) == 1 and settings_file.read_text() == saved_settings
        settings_file.chmod(0o600)
        message_dialog.get_by_role('button', name=labels['close'], exact=True).click()

        page.get_by_role('button', name=labels['help'], exact=True).click()
        page.get_by_role('button', name=labels['learnMore'], exact=True).click()
        expect(message_dialog.get_by_text(desktop.catalog['error']['documentationOpen'])).to_be_visible()
        assert count_dialogs(page) == 1
    print('PASS: a failed settings save after leaving Settings, and a documentation address that cannot be opened, each show one message')


def command_line_settings(desktop):
    """Change the list limit and CLI notification setting in the desktop, then verify their saved
    values through the CLI and after a reload."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('command-line-settings') as home:
        home.configure([])
        page = home.open()
        page.get_by_role('button', name=labels['settings'], exact=True).click()
        expect(page.get_by_label(labels['listLimit'])).to_have_value('20')
        expect(page.get_by_role('checkbox', name=labels['cliNoNotify'])).not_to_be_checked()
        page.get_by_label(labels['listLimit']).fill('0')
        page.get_by_role('checkbox', name=labels['cliNoNotify']).check()
        wait_for_setting(home, 'listLimit', 0)
        wait_for_setting(home, 'cliNoNotify', True)
        page.reload()
        page.get_by_role('button', name=labels['settings'], exact=True).click()
        expect(page.get_by_label(labels['listLimit'])).to_have_value('0')
        expect(page.get_by_role('checkbox', name=labels['cliNoNotify'])).to_be_checked()
        page.get_by_role('checkbox', name=labels['cliNoNotify']).uncheck()
        wait_for_setting(home, 'cliNoNotify', False)
        assert home.run_saferm('config')['listLimit'] == 0
    print('PASS: Settings shows and saves the list limit and the command-line notification setting')


def version_and_documentation(desktop):
    """Compare the Help version with CLI output and check that Learn More passes the documentation
    address to the system opener."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('help') as home:
        home.configure([])
        opener_directory, opened_address = home.directory / 'opener', home.directory / 'opened-address'
        opener_directory.mkdir()
        for opener_name in ('open', 'xdg-open'):
            opener_path = opener_directory / opener_name
            opener_path.write_text('#!/bin/sh\nprintf %s "$1" > "' + str(opened_address) + '"\n')
            opener_path.chmod(0o755)
        home.environment['PATH'] = str(opener_directory) + ':' + home.environment['PATH']
        version = json.loads(subprocess.run([desktop.command, 'version', '--json'], env=home.environment, capture_output=True, text=True, check=True).stdout)['version']
        page = home.open()
        page.get_by_role('button', name=labels['help'], exact=True).click()
        expect(page.get_by_text(format_text(labels['helpVersion'], version=version), exact=True)).to_be_visible()
        page.get_by_role('button', name=labels['learnMore'], exact=True).click()
        for _attempt in poll():
            if opened_address.exists() and opened_address.read_text() == DOCUMENTATION_ADDRESS:
                break
        else:
            raise AssertionError(('the documentation address was never handed over', opened_address.exists()))
        assert page.url == home.address
        expect(page.get_by_text(format_text(labels['helpVersion'], version=version), exact=True)).to_be_visible()
    print('PASS: Help shows the build version, and Learn More hands over the documentation address and keeps the page')


# Desktop layout checks use these dimensions, color schemes, and example paths.
# - WINDOW_SIZES gives the startup and minimum window dimensions in CSS pixels.
# - COLOR_SCHEMES lists the two appearances under test.
# - LONG_NAME exceeds the available column width.
# - LONG_PARENT is the parent directory that a shortened path must still display.
# - DEEP_FOLDERS supplies a path long enough to require shortening at either window size.
WINDOW_SIZES = {'start': (1220, 820), 'minimum': (780, 580)}
COLOR_SCHEMES = ('light', 'dark')
LONG_NAME = 'a-name-wider-than-any-column-' * 6 + 'end.log'
LONG_PARENT = 'exported-spreadsheets-and-charts'
DEEP_FOLDERS = '/'.join(['client-engagements-of-the-northern-region', 'fiscal-year-2026', 'quarterly-reviews-and-forecasts',
                         'supporting-material-for-the-board', 'exported-working-papers'] * 2)
# The most key presses that a walk through every control of a page may take.
MOST_TAB_STOPS = 400


def show_window(page, size_name, color_scheme):
    """Give the page one of the accepted window sizes and a color scheme, and load the app again."""
    width, height = WINDOW_SIZES[size_name]
    page.set_viewport_size({'width': width, 'height': height})
    page.emulate_media(color_scheme=color_scheme)
    page.reload()
    expect(page.get_by_role('main').get_by_role('textbox').first).to_be_visible()


def measure_box(element_locator):
    """Return the bounding box of the single element matched by the locator, failing if it has no
    layout box."""
    expect(element_locator).to_have_count(1)
    element_box = element_locator.bounding_box()
    assert element_box, 'the element is not laid out'
    return element_box


def read_style(element_locator, property_name):
    """Return the element's computed value for the named CSS property."""
    return element_locator.evaluate('(element, name) => getComputedStyle(element)[name]', property_name)


def read_color(color_text):
    """Return the three RGB channels and alpha value parsed from the computed color text, using full
    opacity when alpha is omitted."""
    channels = [float(channel) for channel in re.findall(r'[\d.]+', color_text)]
    return channels[:3], (channels[3] if len(channels) > 3 else 1.0)


def relative_luminance(color_channels):
    """Return the relative luminance of the supplied red, green, and blue channels."""
    linear_channels = [(channel / 255) / 12.92 if channel / 255 <= 0.03928 else (((channel / 255) + 0.055) / 1.055) ** 2.4 for channel in color_channels]
    return 0.2126 * linear_channels[0] + 0.7152 * linear_channels[1] + 0.0722 * linear_channels[2]


def contrast_ratio(first_color_text, second_color_text):
    """Return the contrast ratio of the two computed CSS colors, raising an assertion if either is
    translucent."""
    first_color, first_alpha = read_color(first_color_text)
    second_color, second_alpha = read_color(second_color_text)
    assert first_alpha == 1.0 and second_alpha == 1.0, ('a color is not opaque', first_color_text, second_color_text)
    lighter, darker = sorted((relative_luminance(first_color), relative_luminance(second_color)), reverse=True)
    return (lighter + 0.05) / (darker + 0.05)


# The color of the nearest opaque surface at or above an element.
SURFACE_OF = '''element => {
  for (let ancestor = element; ancestor; ancestor = ancestor.parentElement) {
    const backgroundColor = getComputedStyle(ancestor).backgroundColor;
    const alpha = backgroundColor.startsWith('rgba') ? Number(backgroundColor.slice(5, -1).split(',')[3]) : 1;
    if (alpha === 1) return backgroundColor;
  }
  return getComputedStyle(document.documentElement).backgroundColor;
}'''

# The color of the nearest opaque surface behind an element, which its outline is drawn against.
SURFACE_BEHIND = 'element => (' + SURFACE_OF + ')(element.parentElement)'

# Whether the element and everything that contains it are free of sideways scrolling.
FITS_SIDEWAYS = '''element => {
  for (let container = element; container; container = container.parentElement)
    if (container.scrollWidth > container.clientWidth + 1) return false;
  return true;
}'''

# Whether the element's innermost first child has a box wider and taller than two pixels.
TEXT_IS_SHOWN = '''element => {
  let holder = element;
  while (holder.firstElementChild) holder = holder.firstElementChild;
  const holderBox = holder.getBoundingClientRect();
  return holderBox.width > 2 && holderBox.height > 2;
}'''

# Whether the document fits within the viewport in both dimensions.
WINDOW_HOLDS_PAGE = '''() => {
  const page = document.documentElement;
  return page.scrollHeight <= window.innerHeight && page.scrollWidth <= window.innerWidth;
}'''

# The horizontal position where the contents of an element begin.
CONTENT_START = '''element => {
  const range = document.createRange();
  range.selectNodeContents(element);
  return range.getBoundingClientRect().left;
}'''

# What identifies the focused control, and how its focus is drawn.
FOCUSED_CONTROL = '''() => {
  const element = document.activeElement;
  if (element === document.body || element === document.documentElement) return { isPage: true };
  const style = getComputedStyle(element);
  const surfaceBehind = ''' + SURFACE_BEHIND + ''';
  return {
    isPage: false,
    name: element.getAttribute('aria-label') || element.innerText || element.getAttribute('placeholder') || element.tagName,
    outlineStyle: style.outlineStyle,
    outlineWidth: parseFloat(style.outlineWidth),
    outlineColor: style.outlineColor,
    surface: surfaceBehind(element),
    inWindow: (() => { const elementBox = element.getBoundingClientRect(); return elementBox.left >= 0 && elementBox.right <= window.innerWidth; })(),
    isCovered: (() => {
      const elementBox = element.getBoundingClientRect();
      const frontElement = document.elementFromPoint(elementBox.left + elementBox.width / 2, elementBox.top + elementBox.height / 2);
      return !(frontElement && (element.contains(frontElement) || frontElement.contains(element) || frontElement.parentElement === element.parentElement));
    })(),
  };
}'''


# CSS classes of buttons that have neither an aria-label nor nonblank rendered text.
NAMELESS_BUTTONS = '''() => [...document.querySelectorAll('button')]
  .filter(button => !(button.getAttribute('aria-label') || button.innerText.trim()))
  .map(button => button.className)'''


def read_focused_control(page):
    """Return the focused control's name, or None when the page itself has focus.

    Check that the control is visible and uncovered and that its outline is at least
    two pixels wide with a contrast ratio of at least 3:1 against the surface behind it.
    """
    focused_control = page.evaluate(FOCUSED_CONTROL)
    if focused_control['isPage']:
        return None
    assert focused_control['outlineStyle'] != 'none' and focused_control['outlineWidth'] >= 2, ('focus is not drawn', focused_control)
    assert contrast_ratio(focused_control['outlineColor'], focused_control['surface']) >= 3, ('the focus indicator is too faint', focused_control)
    assert focused_control['inWindow'], ('the focused control is outside the window', focused_control)
    assert not focused_control['isCovered'], ('the focused control is covered or scrolled out of view', focused_control)
    return focused_control['name'].strip()


def tab_through(page, stop_count, key_name='Tab'):
    """Press the key the given number of times and return the name of each control that
    took focus, after checking its focus indicator."""
    control_names = []
    for _stop in range(stop_count):
        page.keyboard.press(key_name)
        control_name = read_focused_control(page)
        if control_name is not None:
            control_names.append(control_name)
    return control_names


def tab_around(page, key_name='Tab'):
    """Press the key until focus is back where the first press put it, and return the name
    of each control that took focus on the way, after checking its focus indicator."""
    control_names = []
    page.keyboard.press(key_name)
    page.evaluate('() => { window.firstFocusedElement = document.activeElement; }')
    for _press in range(MOST_TAB_STOPS):
        control_name = read_focused_control(page)
        if control_name is not None:
            control_names.append(control_name)
        page.keyboard.press(key_name)
        if page.evaluate('() => document.activeElement === window.firstFocusedElement'):
            return control_names
    raise AssertionError('focus did not come back to the control that it reached first')


def expect_tooltip(page, tooltip_text):
    """Wait until exactly one tooltip is present and the tooltip with the supplied name is visible."""
    expect(page.get_by_role('tooltip', name=tooltip_text, exact=True)).to_be_visible()
    expect(page.get_by_role('tooltip')).to_have_count(1)


def assert_tooltip(page, named_control, tooltip_text):
    """Hover over and focus the control to check its tooltip text. Press Escape and check that the
    tooltip closes."""
    named_control.hover()
    expect_tooltip(page, tooltip_text)
    page.mouse.move(0, 0)
    expect(page.get_by_role('tooltip')).to_have_count(0)
    page.keyboard.press('Tab')
    named_control.focus()
    expect_tooltip(page, tooltip_text)
    page.keyboard.press('Escape')
    expect(page.get_by_role('tooltip')).to_have_count(0)


def assert_inside_window(page, element_locator):
    """Check that the element's bounding box fits within the page viewport."""
    element_box = measure_box(element_locator)
    window_width, window_height = page.viewport_size['width'], page.viewport_size['height']
    assert element_box['x'] >= 0 and element_box['x'] + element_box['width'] <= window_width + 0.5, (element_box, window_width)
    assert element_box['y'] >= 0 and element_box['y'] + element_box['height'] <= window_height + 0.5, (element_box, window_height)


def record_surface(page, surfaces, dialog_name, dialog, text_holder):
    """Check dialog bounds, button names, and text contrast, then add the background color to the
    caller's set for this dialog name."""
    expect(dialog).to_be_visible()
    assert_inside_window(page, dialog)
    assert page.evaluate(NAMELESS_BUTTONS) == [], ('a button has no name while a dialog is open', dialog_name, page.evaluate(NAMELESS_BUTTONS))
    dialog_surface = read_style(dialog, 'backgroundColor')
    assert contrast_ratio(read_style(text_holder, 'color'), dialog_surface) >= 4.5, ('the text of a dialog is too faint', dialog_name, dialog_surface)
    surfaces.setdefault(dialog_name, set()).add(dialog_surface)


def seed_history(home):
    """Record one action of each kind that the list has to show, and return them by name."""
    home.configure([])
    records = {
        'attributed': home.run_saferm('delete', str(home.copy_document('attributed-document')), 'Remove an attributed document', '--requester', 'Agent'),
        'unattributed': home.run_saferm('delete', str(home.copy_document('unattributed-document')), 'Remove an unattributed document'),
    }
    (home.directory / DEEP_FOLDERS / 'submitted-and-sent').mkdir(parents=True)
    records['moved'] = home.run_saferm('move', str(home.copy_document(DEEP_FOLDERS + '/quarterly-drafts/brief.txt')),
                                       str(home.directory / DEEP_FOLDERS / 'submitted-and-sent' / 'brief.txt'),
                                       'File the brief', '--requester', 'Claude Code', '--description', 'Agreed with the editor')
    records['deep'] = home.run_saferm('delete', str(home.copy_document(DEEP_FOLDERS + '/' + LONG_PARENT + '/revenue-forecast.xlsx')),
                                      'Superseded by the December forecast', '--requester', 'Agent')
    records['wide'] = home.run_saferm('delete', str(home.copy_document('logs/' + LONG_NAME)), 'Rotated log', '--requester', 'Agent')
    home.configure(['protected-*'])
    records['pending'] = home.run_saferm('delete', str(home.copy_document('protected-document')), 'Request a protected removal', '--requester', 'Agent', exit_code=1)
    return records


def format_request_time(page, action):
    """Return the action's creation date and time as two strings formatted in the browser's locale."""
    return page.evaluate(
        "stamp => [new Date(stamp).toLocaleDateString(undefined, {dateStyle: 'medium'}), new Date(stamp).toLocaleTimeString(undefined, {timeStyle: 'short'})]",
        action['createdAt'])


def list_columns(desktop):
    """Check the positioning, labels, and contents of the history columns at both window sizes in each
    color scheme."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('list-columns') as home:
        records = seed_history(home)
        page = home.open()
        for size_name in WINDOW_SIZES:
            for color_scheme in COLOR_SCHEMES:
                show_window(page, size_name, color_scheme)
                assert measure_box(page.get_by_role('textbox', name=labels['statusFilter']))['y'] < 40, 'the filters are not at the top of the pane'
                date_starts = []
                for record in records.values():
                    history_row = find_row(page, labels, record['id'])
                    date_text, time_text = format_request_time(page, record)
                    date_line, time_line = history_row.get_by_text(date_text, exact=True), history_row.get_by_text(time_text, exact=True)
                    date_box, time_box = measure_box(date_line), measure_box(time_line)
                    date_cell = measure_box(history_row.get_by_role('cell').filter(has=page.locator('time')))
                    assert date_cell['x'] <= date_box['x'] and date_box['x'] + date_box['width'] <= date_cell['x'] + date_cell['width'] + 0.5, 'the date is wider than its cell'
                    assert time_box['y'] >= date_box['y'] + date_box['height'] - 2, ('the time is not under the date', date_box, time_box)
                    for line, line_box in ((date_line, date_box), (time_line, time_box)):
                        assert line_box['height'] < 1.8 * float(read_style(line, 'fontSize')[:-2]), ('a date line wraps', line_box)
                    assert float(read_style(time_line, 'fontSize')[:-2]) < float(read_style(date_line, 'fontSize')[:-2]), 'the time is not smaller than the date'
                    date_starts.append(round(date_box['x'], 1))
                    selection_box = history_row.get_by_role('checkbox')
                    type_icon = measure_box(history_row.get_by_role('img', name=labels['type'][record['type']], exact=True))
                    if selection_box.count():
                        assert date_box['x'] + date_box['width'] <= measure_box(selection_box)['x'] <= type_icon['x'], 'the checkbox is not between the date and the type'
                    assert date_box['x'] + date_box['width'] <= type_icon['x'], 'the type is not after the date'
                    expect(history_row.get_by_text(labels['status'][{1: 'completed', 2: 'pending'}[record['status']]], exact=True)).to_have_count(1)
                assert len(set(date_starts)) == 1, ('the dates do not begin at one position', date_starts)
                assert records['pending']['id'] and find_row(page, labels, records['pending']['id']).get_by_role('checkbox').count() == 0

                shown_headings = {}
                for heading in page.get_by_role('columnheader').all():
                    heading_name = heading.inner_text().strip()
                    assert heading_name, 'a column has no programmatic name'
                    if heading.evaluate(TEXT_IS_SHOWN):
                        shown_headings[heading_name] = heading
                assert set(shown_headings) == {labels['created'], labels['requester'], labels['statusLabel']}, set(shown_headings)
                for hidden_name in (labels['file'], labels['actions']):
                    expect(page.get_by_role('columnheader', name=hidden_name, exact=True)).to_have_count(1)
                attributed_row = find_row(page, labels, records['attributed']['id'])
                date_text, _time_text = format_request_time(page, records['attributed'])
                heading_values = {
                    labels['created']: attributed_row.get_by_text(date_text, exact=True),
                    labels['requester']: attributed_row.get_by_text('Agent', exact=True),
                    labels['statusLabel']: attributed_row.get_by_text(labels['status']['completed'], exact=True),
                }
                for heading_name, value in heading_values.items():
                    heading_text_start = shown_headings[heading_name].evaluate(CONTENT_START)
                    value_start = value.locator('xpath=ancestor::td[1]').evaluate(CONTENT_START)
                    assert abs(heading_text_start - value_start) <= 1.5, ('a heading does not begin where its values begin', heading_name, heading_text_start, value_start)
                requester_column = [heading.inner_text().strip() for heading in page.get_by_role('columnheader').all()].index(labels['requester'])
                assert attributed_row.get_by_role('cell').nth(requester_column).inner_text().strip() == 'Agent'
                assert find_row(page, labels, records['unattributed']['id']).get_by_role('cell').nth(requester_column).inner_text().strip() == ''
    print('PASS: the list starts at the top; dates are on two lines, in their own cells, at one position; type, requester, and status have their places; headings line up with their values')


# The top edge of the first line of text that an element holds.
FIRST_LINE_TOP = '''element => {
  const firstLine = document.createRange();
  firstLine.selectNodeContents(element);
  return firstLine.getClientRects()[0].top;
}'''


def id_column(desktop):
    """Check that the first column shows the numeric action ID and that it remains aligned and
    readable across row states and color schemes."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('id-column') as home:
        records = seed_history(home)
        page = home.open()
        for size_name in WINDOW_SIZES:
            for color_scheme in COLOR_SCHEMES:
                show_window(page, size_name, color_scheme)
                expect(page.get_by_role('columnheader').first).to_have_accessible_name(labels['idLabel'])
                for record_name in ('pending', 'attributed', 'moved'):
                    record_id = records[record_name]['id']
                    record_row = find_row(page, labels, record_id)
                    id_cell = record_row.get_by_role('cell').first
                    expect(id_cell).to_have_text(str(record_id))
                    request_time = record_row.locator('time')
                    id_box, date_box = measure_box(id_cell), measure_box(request_time)
                    assert id_box['x'] + id_box['width'] <= date_box['x'] + 0.5, ('the ID is not before the request date', id_box, date_box)
                    assert abs(id_cell.evaluate(FIRST_LINE_TOP) - request_time.evaluate(FIRST_LINE_TOP)) <= 4, ('the ID is not level with the date', record_name, size_name)
                    assert contrast_ratio(read_style(id_cell, 'color'), id_cell.evaluate(SURFACE_BEHIND)) >= 4.5, \
                        ('the ID is hard to read', record_name, color_scheme)
                # The ID stays readable on each surface that a row takes: under the pointer, with keyboard focus, and with its details open.
                pending_row = find_row(page, labels, records['pending']['id'])
                pending_id = pending_row.get_by_role('cell').first
                details_control = find_details_control(page, labels, records['pending']['id'])
                # The pointer leaves the row before the last two states are measured, so that each state is measured by itself.
                for row_state, enter_state, leaves_pointer in (('under the pointer', pending_row.hover, True), ('with focus', pending_row.focus, False), ('with details open', details_control.click, False)):
                    enter_state()
                    if not leaves_pointer:
                        page.mouse.move(2, 2)
                    page.wait_for_timeout(250)
                    assert contrast_ratio(read_style(pending_id, 'color'), pending_id.evaluate(SURFACE_BEHIND)) >= 4.5, \
                        ('the ID is hard to read on a row ' + row_state, color_scheme, size_name)
                    page.mouse.move(2, 2)
                    page.locator('body').click(position={'x': 2, 'y': 2})
                details_control.click()
                page.mouse.move(2, 2)
    print('PASS: a row begins with the ID of its record as a number alone, before the request date and level with it, readable in both schemes')


def list_paths(desktop):
    """Check path shortening, wrapping, whitespace, and full-path tooltips. Verify that move paths
    show their direction at both window widths."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('list-paths') as home:
        records = seed_history(home)
        home.configure([])
        (home.directory / DEEP_FOLDERS / '2026' / 'reports' / 'drafts').mkdir(parents=True)
        year_move = home.run_saferm('move', str(home.copy_document(DEEP_FOLDERS + '/2025/reports/drafts/summary.txt')),
                                    str(home.directory / DEEP_FOLDERS / '2026' / 'reports' / 'drafts' / 'summary.txt'), 'Carry the summary into the new year')
        one_space_delete = home.run_saferm('delete', str(home.copy_document(DEEP_FOLDERS + '/tax return.txt')), 'Remove the first copy')
        two_space_delete = home.run_saferm('delete', str(home.copy_document(DEEP_FOLDERS + '/tax  return.txt')), 'Remove the second copy')
        page = home.open()
        for size_name in WINDOW_SIZES:
            show_window(page, size_name, 'light')
            item_column = [heading.inner_text().strip() for heading in page.get_by_role('columnheader').all()].index(labels['file'])
            deep_row = find_row(page, labels, records['deep']['id'])
            deep_name = deep_row.get_by_text('revenue-forecast.xlsx', exact=True)
            deep_text = deep_name.evaluate('element => element.parentElement.innerText')
            assert deep_text.startswith('…/') and deep_text.endswith('/' + LONG_PARENT + '/revenue-forecast.xlsx'), deep_text
            assert deep_text != records['deep']['source']
            assert int(read_style(deep_name, 'fontWeight')) > int(deep_name.evaluate('element => getComputedStyle(element.previousElementSibling).fontWeight')), 'the name is not heavier than its directories'
            expect(deep_row.get_by_role('cell').nth(item_column).get_by_text('revenue-forecast.xlsx', exact=True)).to_have_count(1)
            line_height = float(read_style(deep_name, 'lineHeight')[:-2])

            wide_row = find_row(page, labels, records['wide']['id'])
            wide_name = wide_row.get_by_text(LONG_NAME, exact=True)
            wide_text = wide_name.evaluate('element => element.parentElement.innerText')
            assert wide_text.replace('\n', '') == '…/logs/' + LONG_NAME, wide_text
            assert measure_box(wide_name)['height'] > 1.5 * line_height, 'the wide name does not wrap'
            wide_cell = wide_row.get_by_role('cell').nth(item_column)
            assert wide_cell.evaluate('element => element.scrollWidth <= element.clientWidth + 1'), 'the wide name is cut off'

            deep_row.get_by_role('checkbox').focus()
            page.keyboard.press('Tab')
            expect_tooltip(page, records['deep']['source'])
            page.keyboard.press('Escape')
            deep_name.hover()
            expect_tooltip(page, records['deep']['source'])
            page.mouse.move(0, 0)
            expect(page.get_by_role('tooltip')).to_have_count(0)

            for space_delete, spaced_name in ((one_space_delete, 'tax return.txt'), (two_space_delete, 'tax  return.txt')):
                spaced_element = find_row(page, labels, space_delete['id']).get_by_text('return.txt').first
                assert spaced_element.evaluate('element => element.innerText') == spaced_name, 'a name is not printed with the spaces that it has'
                spaced_element.hover()
                expect_tooltip(page, space_delete['source'])
                assert page.get_by_role('tooltip').evaluate('element => element.innerText') == space_delete['source'], 'a whole path is not shown with the spaces that it has'
                page.mouse.move(0, 0)
                expect(page.get_by_role('tooltip')).to_have_count(0)

            year_names = find_row(page, labels, year_move['id']).get_by_text('summary.txt', exact=True)
            expect(year_names).to_have_count(2)
            year_source_text = year_names.nth(0).evaluate('element => element.parentElement.innerText').replace('\n', '')
            year_destination_text = year_names.nth(1).evaluate('element => element.parentElement.innerText').replace('\n', '')
            assert year_source_text.startswith('…/') and year_source_text.endswith('/2025/reports/drafts/summary.txt'), year_source_text
            assert year_destination_text.startswith('…/') and year_destination_text.endswith('/2026/reports/drafts/summary.txt'), year_destination_text

            move_row = find_row(page, labels, records['moved']['id'])
            name_elements = move_row.get_by_text('brief.txt', exact=True)
            expect(name_elements).to_have_count(2)
            source_box, destination_box = name_elements.nth(0).bounding_box(), name_elements.nth(1).bounding_box()
            arrow_box = measure_box(move_row.get_by_role('img', name=labels['destination'], exact=True))
            source_text = name_elements.nth(0).evaluate('element => element.parentElement.innerText')
            destination_text = name_elements.nth(1).evaluate('element => element.parentElement.innerText')
            assert source_text.endswith('/quarterly-drafts/brief.txt') and destination_text.endswith('/submitted-and-sent/brief.txt'), (source_text, destination_text)
            assert arrow_box['x'] < destination_box['x'] and abs(arrow_box['y'] - destination_box['y']) < line_height, 'the arrow does not lead to the destination'
            if size_name == 'start':
                assert abs(source_box['y'] - destination_box['y']) < 2 and source_box['x'] < arrow_box['x'], ('the two ends are not on one line', source_box, destination_box)
            else:
                assert destination_box['y'] >= source_box['y'] + source_box['height'] - 2, ('the destination is not under the source', source_box, destination_box)
            move_row.focus()
            page.keyboard.press('Tab')
            page.keyboard.press('Tab')
            expect_tooltip(page, records['moved']['source'])
            page.keyboard.press('Tab')
            expect_tooltip(page, records['moved']['destination'])
            page.keyboard.press('Escape')

            reason = move_row.get_by_text('File the brief', exact=True)
            reason_box, destination_box = measure_box(reason), name_elements.nth(1).bounding_box()
            assert reason_box['y'] >= destination_box['y'] + destination_box['height'] - 2, 'the reason is not under the paths'

        page.set_viewport_size({'width': 1200 + 12 * len(records['deep']['source']), 'height': 820})
        page.reload()
        deep_name = find_row(page, labels, records['deep']['id']).get_by_text('revenue-forecast.xlsx', exact=True)
        assert deep_name.evaluate('element => element.parentElement.innerText') == records['deep']['source'], 'a path that fits is not printed whole'
    print('PASS: paths are printed once, shortened to their last directories or wrapped with parent and name entire, shown whole on focus and under the pointer, and a move keeps its direction')


def list_controls(desktop):
    """Check the order, size, alignment, and tooltips of history controls, and verify that the purge
    button shows the selection count and fits the toolbar."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('list-controls') as home:
        home.configure([])
        for document_number in range(20):
            home.run_saferm('delete', str(home.copy_document(LONG_PARENT + '/older-document-' + str(document_number))), 'Remove an older document')
        records = seed_history(home)
        page = home.open()
        for size_name in WINDOW_SIZES:
            for color_scheme in COLOR_SCHEMES:
                show_window(page, size_name, color_scheme)
                assert page.get_by_role('table').evaluate(FITS_SIDEWAYS), 'the list scrolls sideways'
                assert page.evaluate(WINDOW_HOLDS_PAGE), 'the window scrolls as a whole'
                assert page.evaluate(NAMELESS_BUTTONS) == [], ('a button of the list has no name', page.evaluate(NAMELESS_BUTTONS))
                control_sizes, group_ends = set(), set()
                for record in records.values():
                    history_row = find_row(page, labels, record['id'])
                    row_cells = [row_cell.bounding_box() for row_cell in history_row.get_by_role('cell').all()]
                    for earlier_cell, later_cell in zip(row_cells, row_cells[1:]):
                        assert earlier_cell['x'] + earlier_cell['width'] <= later_cell['x'] + 0.5, ('two cells overlap', earlier_cell, later_cell)
                    assert row_cells[-1]['x'] + row_cells[-1]['width'] <= page.viewport_size['width'] + 0.5, 'a row ends outside the window'
                    for row_cell in history_row.get_by_role('cell').all():
                        assert row_cell.evaluate('element => element.scrollWidth <= element.clientWidth + 1'), ('a cell overflows', row_cell.inner_text())
                    row_controls = history_row.get_by_role('button').all()
                    assert row_controls, 'a row has no control'
                    for row_control in row_controls:
                        control_box = row_control.bounding_box()
                        control_sizes.add((round(control_box['width']), round(control_box['height'])))
                        assert row_cells[-1]['x'] <= control_box['x'] and control_box['x'] + control_box['width'] <= row_cells[-1]['x'] + row_cells[-1]['width'] + 0.5, 'a control is outside its cell'
                    last_box = row_controls[-1].bounding_box()
                    group_ends.add(round(last_box['x'] + last_box['width']))
                assert len(control_sizes) == 1 and min(control_sizes.pop()) >= 24, ('the row controls differ in size or are under 24 pixels', control_sizes)
                assert len(group_ends) == 1, ('the row controls do not end at one position', group_ends)

        show_window(page, 'minimum', 'dark')
        pending_row = find_row(page, labels, records['pending']['id'])
        pending_controls = [row_control.get_attribute('aria-label') or row_control.inner_text() for row_control in pending_row.get_by_role('button').all()]
        assert pending_controls == [labels['approve'], labels['deny'], labels['details'] + ' #' + str(records['pending']['id'])], pending_controls
        for control_name in ('approve', 'deny'):
            assert_tooltip(page, pending_row.get_by_role('button', name=labels[control_name], exact=True), labels[control_name])
        completed_row = find_row(page, labels, records['attributed']['id'])
        assert_tooltip(page, completed_row.get_by_role('button', name=labels['restore'], exact=True), labels['restore'])
        assert_tooltip(page, page.get_by_role('button', name=labels['nextPage'], exact=True), labels['nextPage'])
        expect(page.get_by_role('button', name=labels['previousPage'], exact=True)).to_be_disabled()
        type_icon = completed_row.get_by_role('img', name=labels['type']['delete'], exact=True)
        type_icon.hover()
        expect_tooltip(page, labels['type']['delete'])
        page.mouse.move(0, 0)
        move_icon = find_row(page, labels, records['moved']['id']).get_by_role('img', name=labels['type']['move'], exact=True)
        assert move_icon.inner_html() != type_icon.inner_html(), 'a delete and a move have the same icon'

        for color_scheme in COLOR_SCHEMES:
            show_window(page, 'minimum', color_scheme)
            sidebar = page.get_by_role('complementary')
            selection_box = find_row(page, labels, records['attributed']['id']).get_by_role('checkbox')
            unchecked_fill = read_style(selection_box, 'backgroundColor')
            expect(page.get_by_role('button', name=format_text(labels['purgeSelected'], count=1))).to_have_count(0)
            selection_box.check()
            find_row(page, labels, records['unattributed']['id']).get_by_role('checkbox').check()
            expect(selection_box).to_be_checked()
            assert read_style(selection_box, 'backgroundColor') != unchecked_fill, 'a checked box is drawn like an unchecked one'
            purge_control = page.get_by_role('button', name=format_text(labels['purgeSelected'], count=2), exact=True)
            purge_box = measure_box(purge_control)
            assert purge_box['y'] + purge_box['height'] <= measure_box(page.get_by_role('columnheader', name=labels['created'], exact=True))['y'] + 1, 'permanent deletion is not above the rows'
            assert_inside_window(page, purge_control)
            expect(sidebar.get_by_role('button', name=re.compile(labels['purge']))).to_have_count(0)
            for window_width in range(WINDOW_SIZES['minimum'][0], WINDOW_SIZES['start'][0] + 1, 10):
                page.set_viewport_size({'width': window_width, 'height': WINDOW_SIZES['minimum'][1]})
                assert_inside_window(page, purge_control)
                assert purge_control.evaluate('element => [element, ...element.querySelectorAll("*")].every(part => part.scrollWidth <= part.clientWidth + 1)'), \
                    ('the label of permanent deletion is cut off at a window width of', window_width)
    print('PASS: row controls are named icon buttons of one size that end at one position, nothing overflows or overlaps, and permanent deletion with its count sits in the toolbar')


def sidebar_creation(desktop):
    """Check the collapsed sidebar tooltips and verify that opening and canceling a blank delete form
    preserves selected actions."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('sidebar-creation') as home:
        records = seed_history(home)
        page = home.open()
        for size_name in WINDOW_SIZES:
            show_window(page, size_name, 'light')
            sidebar = page.get_by_role('complementary')
            if size_name == 'minimum':
                for control_name in ('operations', 'maintenance', 'help', 'darkMode', 'settings'):
                    assert_tooltip(page, sidebar.get_by_role('button', name=labels[control_name], exact=True), labels[control_name])
            for record_name in ('attributed', 'unattributed', 'deep'):
                find_row(page, labels, records[record_name]['id']).get_by_role('checkbox').check()
            delete_form = open_creation_form(page, labels, 'delete')
            for field in delete_form.get_by_role('textbox').all():
                expect(field).to_have_value('')
            expect(page.get_by_role('tooltip')).to_have_count(0)
            delete_form.get_by_role('button', name=labels['cancel'], exact=True).click()
            expect(delete_form).to_have_count(0)
            for record_name in ('attributed', 'unattributed', 'deep'):
                expect(find_row(page, labels, records[record_name]['id']).get_by_role('checkbox')).to_be_checked()
            assert len(home.run_saferm('list')) == len(records)
    print('PASS: the collapsed sidebar names its lower controls in tooltips, and with rows checked a delete started from the sidebar opens a blank form and keeps the rows checked')


# The width that the printed name of a sidebar control takes up, and how far its right end is from the control's left edge.
# Lettering counts only where it can be seen: text of any depth inside the control that is drawn at a size, not hidden, and not transparent.
PRINTED_NAME = '''control => {
  const controlBox = control.getBoundingClientRect();
  const textParts = document.createTreeWalker(control, NodeFilter.SHOW_TEXT);
  const printedName = document.createRange();
  let nameWidth = 0;
  let nameEnd = 0;
  for (let textPart = textParts.nextNode(); textPart; textPart = textParts.nextNode()) {
    if (!textPart.textContent.trim()) continue;
    const letterColor = getComputedStyle(textPart.parentElement).color;
    let isSeen = !letterColor.startsWith('rgba') || Number(letterColor.slice(5, -1).split(',')[3]) > 0;
    for (let holder = textPart.parentElement; holder && isSeen; holder = holder.parentElement) {
      const holderStyle = getComputedStyle(holder);
      isSeen = holderStyle.visibility === 'visible' && holderStyle.display !== 'none' && Number(holderStyle.opacity) > 0;
    }
    if (!isSeen) continue;
    printedName.selectNodeContents(textPart);
    const nameBox = printedName.getBoundingClientRect();
    nameWidth += nameBox.width;
    nameEnd = Math.max(nameEnd, nameBox.right - controlBox.left);
  }
  return { width: nameWidth, end: nameEnd };
}'''

# The horizontal middle of the symbol that a sidebar control begins with.
SYMBOL_MIDDLE = "control => { const symbolBox = control.firstElementChild.getBoundingClientRect(); return symbolBox.x + symbolBox.width / 2; }"


def new_operation_control(desktop):
    """Check the position, label, and icon alignment of the New operation control in the expanded and
    collapsed sidebar."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('new-operation-control') as home:
        home.configure([])
        page = home.open()
        for size_name in WINDOW_SIZES:
            show_window(page, size_name, 'light')
            sidebar = page.get_by_role('complementary')
            control = sidebar.get_by_role('button', name=labels['newOperation'], exact=True)
            logo_box = measure_box(sidebar.get_by_role('img', name=labels['appName'], exact=True))
            navigation_box = measure_box(sidebar.get_by_role('navigation'))
            control_box = measure_box(control)
            assert logo_box['y'] + logo_box['height'] <= control_box['y'] and control_box['y'] + control_box['height'] <= navigation_box['y'], \
                ('the control is not between the logo and the navigation', logo_box, control_box, navigation_box)
            for command_name in (labels['newDelete'], labels['newMove']):
                expect(sidebar.get_by_role('button', name=command_name, exact=True)).to_have_count(0)
            printed_name = control.evaluate(PRINTED_NAME)
            if size_name == 'minimum':
                assert printed_name['width'] == 0, ('the collapsed sidebar prints the name beside the symbol', printed_name)
                assert_tooltip(page, control, labels['newOperation'])
            else:
                assert printed_name['width'] > 0 and printed_name['end'] <= control_box['width'], \
                    ('the wide sidebar does not print the whole name', printed_name, control_box)
                control.hover()
                page.wait_for_timeout(700)
                expect(page.get_by_role('tooltip')).to_have_count(0)
            sidebar_controls = sidebar.get_by_role('button').all()
            heights = [sidebar_control.bounding_box()['height'] for sidebar_control in sidebar_controls]
            symbol_middles = [sidebar_control.evaluate(SYMBOL_MIDDLE) for sidebar_control in sidebar_controls]
            assert max(heights) - min(heights) <= 1, ('the sidebar controls are not of one height', size_name, heights)
            assert max(symbol_middles) - min(symbol_middles) <= 1, ('the symbols of the sidebar controls do not line up', size_name, symbol_middles)
    print('PASS: one control for a new operation sits between the logo and the navigation, named in print or by tooltip, in the layout of the other sidebar controls')


def new_operation_group(desktop):
    """Open the operation commands with the pointer and keyboard. Check their placement and focus when
    the group closes or a blank form is canceled."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('new-operation-group') as home:
        home.configure([])
        page = home.open()
        for size_name in WINDOW_SIZES:
            for color_scheme in COLOR_SCHEMES:
                show_window(page, size_name, color_scheme)
                sidebar = page.get_by_role('complementary')
                control = sidebar.get_by_role('button', name=labels['newOperation'], exact=True)
                group = sidebar.get_by_role('group', name=labels['newOperation'], exact=True)
                commands = group.get_by_role('button')
                expect(control).to_have_attribute('aria-expanded', 'false')
                plus_mark = control.locator('svg')
                assert contrast_ratio(read_style(plus_mark, 'color'), plus_mark.evaluate(SURFACE_BEHIND)) >= 3, \
                    ('the plus is hard to see on its mark', color_scheme)

                control.click()
                expect(control).to_have_attribute('aria-expanded', 'true')
                expect(commands).to_have_text([labels['newDelete'], labels['newMove']])
                control_box = measure_box(control)
                navigation_box = measure_box(sidebar.get_by_role('navigation'))
                bottom_of_rows = control_box['y'] + control_box['height']
                for command in commands.all():
                    command_box = measure_box(command)
                    assert command_box['y'] >= bottom_of_rows - 0.5 and command_box['x'] == control_box['x'] and command_box['width'] == control_box['width'], \
                        ('a command is not a row beneath the control', control_box, command_box)
                    printed_name = command.evaluate(PRINTED_NAME)
                    assert (printed_name['width'] == 0) == (size_name == 'minimum'), ('a command prints its name only in the wide sidebar', size_name, printed_name)
                    bottom_of_rows = command_box['y'] + command_box['height']
                assert navigation_box['y'] >= bottom_of_rows, ('the commands cover the navigation', navigation_box, bottom_of_rows)
                assert_inside_window(page, sidebar.get_by_role('button', name=labels['settings'], exact=True))
                sidebar_controls = sidebar.get_by_role('button').all()
                heights = [sidebar_control.bounding_box()['height'] for sidebar_control in sidebar_controls]
                symbol_middles = [sidebar_control.evaluate(SYMBOL_MIDDLE) for sidebar_control in sidebar_controls]
                assert max(heights) - min(heights) <= 1, ('the sidebar controls are not of one height while the group is open', size_name, heights)
                assert max(symbol_middles) - min(symbol_middles) <= 1, ('the symbols do not line up while the group is open', size_name, symbol_middles)

                control.click()
                expect(commands).to_have_count(0)
                expect(control).to_have_attribute('aria-expanded', 'false')

                if size_name == 'minimum':
                    # The tooltip check ends with Escape, which also closes the group, so the group is opened for each command.
                    for command_name in (labels['newDelete'], labels['newMove']):
                        control.click()
                        assert_tooltip(page, group.get_by_role('button', name=command_name, exact=True), command_name)
                        expect(commands).to_have_count(0)

                control.focus()
                page.keyboard.press('Enter')
                expect(commands).to_have_count(2)
                page.keyboard.press('Tab')
                expect(commands.nth(0)).to_be_focused()
                page.keyboard.press('Escape')
                expect(commands).to_have_count(0)
                expect(page.get_by_role('dialog')).to_have_count(0)
                expect(control).to_be_focused()

                page.keyboard.press('Enter')
                page.keyboard.press('Tab')
                page.keyboard.press('Tab')
                expect(commands.nth(1)).to_be_focused()
                page.keyboard.press('Enter')
                move_form = page.get_by_role('dialog')
                for field_name in ('source', 'destination', 'reason'):
                    expect(move_form.get_by_role('textbox', name=labels[field_name])).to_have_value('')
                expect(commands).to_have_count(0)
                page.keyboard.press('Escape')
                expect(move_form).to_have_count(0)
                expect(control).to_be_focused()

                control.click()
                commands.nth(0).click()
                delete_form = page.get_by_role('dialog')
                expect(delete_form.get_by_role('textbox', name=labels['source'])).to_have_value('')
                expect(delete_form.get_by_role('textbox', name=labels['destination'])).to_have_count(0)
                delete_form.get_by_role('button', name=labels['cancel'], exact=True).click()
                expect(delete_form).to_have_count(0)
                expect(commands).to_have_count(0)
                expect(control).to_be_focused()
        assert home.run_saferm('list') == []
    print('PASS: the control opens its two commands in rows beneath it and above the navigation, closes them again, the keyboard alone opens a blank form, and a canceled form returns focus to the control')


def open_group_closes(desktop):
    """Check that leaving the operation group by pointer, touch, or keyboard closes it and still
    activates the intended control."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('open-group-closes') as home:
        records = seed_history(home)
        page = home.open()
        for size_name in WINDOW_SIZES:
            show_window(page, size_name, 'light')
            sidebar = page.get_by_role('complementary')
            control = sidebar.get_by_role('button', name=labels['newOperation'], exact=True)
            commands = sidebar.get_by_role('group', name=labels['newOperation'], exact=True).get_by_role('button')
            selection_box = find_row(page, labels, records['attributed']['id']).get_by_role('checkbox')

            control.click()
            expect(commands).to_have_count(2)
            selection_box.check()
            expect(commands).to_have_count(0)
            expect(control).to_have_attribute('aria-expanded', 'false')
            expect(selection_box).to_be_checked()
            selection_box.uncheck()

            # A gesture outside the group that ends without a click closes it as well: a press of the secondary button, and of the middle one.
            for other_button in ('right', 'middle'):
                control.click()
                expect(commands).to_have_count(2)
                find_row(page, labels, records['attributed']['id']).get_by_role('cell').first.click(button=other_button)
                expect(commands).to_have_count(0)
                page.keyboard.press('Escape')

            control.focus()
            page.keyboard.press('Enter')
            expect(commands).to_have_count(2)
            for _press in range(3):
                page.keyboard.press('Tab')
            expect(commands).to_have_count(0)
            expect(page.get_by_role('dialog')).to_have_count(0)

            # A press on a control that the closing group moves still acts on that control: one click goes from Help to the list.
            list_control = sidebar.get_by_role('button', name=labels['operations'], exact=True)
            sidebar.get_by_role('button', name=labels['help'], exact=True).click()
            expect(list_control).not_to_have_attribute('aria-current', 'page')
            control.click()
            expect(commands).to_have_count(2)
            list_control.click()
            expect(commands).to_have_count(0)
            expect(list_control).to_have_attribute('aria-current', 'page')
            expect(page.get_by_role('main').get_by_role('table')).to_be_visible()

            # The same holds for a tap on a touchscreen: one tap goes from Help to the list.
            width, height = WINDOW_SIZES[size_name]
            touch_page = desktop.browser.new_context(has_touch=True, viewport={'width': width, 'height': height}).new_page()
            home.pages.append(touch_page)
            touch_page.goto(home.address)
            touch_sidebar = touch_page.get_by_role('complementary')
            touch_list_control = touch_sidebar.get_by_role('button', name=labels['operations'], exact=True)
            touch_sidebar.get_by_role('button', name=labels['help'], exact=True).tap()
            expect(touch_list_control).not_to_have_attribute('aria-current', 'page')
            touch_sidebar.get_by_role('button', name=labels['newOperation'], exact=True).tap()
            expect(touch_sidebar.get_by_role('group', name=labels['newOperation'], exact=True).get_by_role('button')).to_have_count(2)
            touch_list_control.tap()
            expect(touch_sidebar.get_by_role('group', name=labels['newOperation'], exact=True)).to_have_count(0)
            expect(touch_list_control).to_have_attribute('aria-current', 'page')
            touch_page.close()
        assert len(home.run_saferm('list')) == len(records)
    print('PASS: the open group of New operation closes when the pointer is pressed elsewhere, which still acts where it lands, and when keyboard focus leaves the group')


def record_details(desktop):
    """Expand and collapse a failed action and check that its diagnostic wraps in a readable row
    directly beneath the action."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('record-details') as home:
        home.configure([])
        other_action = home.run_saferm('delete', str(home.copy_document('other-document')), 'Remove another document')
        locked_directory = home.directory / 'locked'
        failed_action = home.run_saferm('delete', str(home.copy_document('locked/' + LONG_NAME)), 'Remove a document that cannot return')
        locked_directory.chmod(0o555)
        home.run_saferm('restore', str(failed_action['id']), exit_code=1)
        locked_directory.chmod(0o755)
        failed_action = home.view(failed_action['id'])
        assert failed_action['failure'] and LONG_NAME in failed_action['failure'], failed_action
        page = home.open()
        for size_name in WINDOW_SIZES:
            for color_scheme in COLOR_SCHEMES:
                show_window(page, size_name, color_scheme)
                details_control = find_details_control(page, labels, failed_action['id'])
                expect(details_control).to_have_attribute('aria-expanded', 'false')
                details_control.click()
                expect(details_control).to_have_attribute('aria-expanded', 'true')
                diagnostic = page.get_by_text(failed_action['failure'], exact=True)
                diagnostic_box = measure_box(diagnostic)
                record_row = find_row(page, labels, failed_action['id'])
                details_row = page.get_by_role('row').filter(has=diagnostic)
                record_box, details_box = measure_box(record_row), measure_box(details_row)
                assert abs(details_box['y'] - (record_box['y'] + record_box['height'])) <= 1, ('the details are not directly under their record', record_box, details_box)
                assert measure_box(find_row(page, labels, other_action['id']))['y'] >= details_box['y'] + details_box['height'] - 1, 'the next record is not under the details'
                path_start = measure_box(record_row.get_by_text(LONG_NAME, exact=True))['x']
                table_box = measure_box(page.get_by_role('table'))
                details_cell = details_row.get_by_role('cell').last
                details_start = details_cell.evaluate(CONTENT_START)
                assert abs(details_start - path_start) <= 2, ('the details do not begin at the position of the paths', details_start, path_start)
                details_cell_box = measure_box(details_cell)
                assert details_cell_box['x'] + details_cell_box['width'] >= table_box['x'] + table_box['width'] - 1, 'the details do not reach the right edge of the list'
                assert diagnostic_box['x'] + diagnostic_box['width'] <= page.viewport_size['width'], 'the diagnostic leaves the window'
                assert details_cell.evaluate('element => element.scrollWidth <= element.clientWidth + 1'), 'the diagnostic is cut off'
                assert page.get_by_role('table').evaluate(FITS_SIDEWAYS), 'the list scrolls sideways'
                assert contrast_ratio(read_style(diagnostic, 'color'), details_row.evaluate(SURFACE_OF)) >= 4.5, 'the diagnostic is too faint'
                details_control.click()
                expect(page.get_by_text(failed_action['failure'], exact=True)).to_have_count(0)
    print('PASS: details are disclosed in a row under their record, from the paths to the right edge, and a long diagnostic wraps inside the list')


def focus_indicators(desktop):
    """Navigate the list and dialogs by keyboard to check focus order, visibility, outline thickness,
    and contrast."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('focus-indicators') as home:
        records = seed_history(home)
        original_path = home.copy_document('original-document')
        deleted_action = home.run_saferm('delete', str(original_path), 'Remove the original')
        original_path.write_bytes(cli_baseline.occupant_bytes())
        home.configure(['protected-*', str(original_path)])
        page = home.open()
        for size_name in WINDOW_SIZES:
            for color_scheme in COLOR_SCHEMES:
                show_window(page, size_name, color_scheme)
                page.locator('body').click(position={'x': 2, 'y': 2})
                required = [labels['newOperation'], labels['operations'], labels['settings'], labels['refresh'], labels['approve'], labels['deny'],
                            labels['restore'], labels['details'] + ' #' + str(records['pending']['id']), format_text(labels['selectOperation'], id=records['attributed']['id'])]
                for key_name in ('Tab', 'Shift+Tab'):
                    visited = tab_around(page, key_name)
                    missing = [control_name for control_name in required if control_name not in visited]
                    assert not missing, ('the keyboard did not reach', key_name, missing, visited)

                move_form = open_creation_form(page, labels, 'move')
                fill_form(move_form, labels, home.directory / 'quarterly-drafts', 'File the drafts', home.directory / 'archive')
                move_form.get_by_role('textbox', name=labels['source']).focus()
                page.keyboard.press('Shift+Tab')
                form_controls = tab_through(page, 10)
                missing = [control_name for control_name in (
                    labels['source'], labels['destination'], labels['reason'], labels['moveSubmit'], labels['cancel'],
                    labels['chooseFile'] + ': ' + labels['source'], labels['chooseFolder'] + ': ' + labels['source'],
                    labels['chooseFile'] + ': ' + labels['destination'], labels['chooseFolder'] + ': ' + labels['destination']) if control_name not in form_controls]
                assert not missing, ('the keyboard did not reach', missing, form_controls)
                assert_inside_window(page, move_form)
                move_form.get_by_role('button', name=labels['cancel'], exact=True).click()

                find_row(page, labels, deleted_action['id']).get_by_role('button', name=labels['restore'], exact=True).click()
                page.get_by_role('dialog', name=labels['restoreTitle']).get_by_role('button', name=labels['restore'], exact=True).click()
                question = page.get_by_role('dialog', name=labels['confirmationTitle'])
                expect(question.get_by_role('button', name=labels['cancel'], exact=True)).to_be_focused()
                assert read_focused_control(page) == labels['cancel'], 'the question does not draw focus when it opens'
                assert question.inner_text().count(str(original_path)) == 1
                assert_inside_window(page, question)
                question_controls = tab_through(page, 3) + tab_through(page, 3, 'Shift+Tab')
                assert set(question_controls) == {labels['confirm'], labels['cancel']}, question_controls
                question.get_by_role('button', name=labels['cancel'], exact=True).click()
                expect(question).to_have_count(0)
        show_window(page, 'minimum', 'dark')
        find_row(page, labels, deleted_action['id']).get_by_role('button', name=labels['restore'], exact=True).click()
        page.get_by_role('dialog', name=labels['restoreTitle']).get_by_role('button', name=labels['restore'], exact=True).click()
        page.get_by_role('dialog', name=labels['confirmationTitle']).get_by_role('button', name=labels['confirm'], exact=True).click()
        notice = page.get_by_role('dialog', name=labels['requestPending'])
        expect(notice).to_be_visible()
        assert_inside_window(page, notice)
        assert read_focused_control(page) == labels['close'], 'the notice does not draw focus when it opens'
        notice_controls = tab_through(page, 2)
        assert notice_controls == [labels['close'], labels['close']], notice_controls
        assert page.evaluate(NAMELESS_BUTTONS) == [], ('a button has no name while the notice is open', page.evaluate(NAMELESS_BUTTONS))
        assert notice.evaluate('element => element.scrollWidth <= element.clientWidth + 1'), 'the notice is cut off'
    print('PASS: every control that the keyboard reaches on the list, in a form, in a question, and in a notice shows a focus indicator with enough thickness and contrast inside the window')


def creation_forms(desktop):
    """Check the size, field order, close button, and direction marker of the delete and move forms at
    both window sizes."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('creation-forms') as home:
        home.configure([])
        page = home.open()
        for size_name in WINDOW_SIZES:
            for color_scheme in COLOR_SCHEMES:
                show_window(page, size_name, color_scheme)
                for operation_type, submit_name in (('delete', 'deleteSubmit'), ('move', 'moveSubmit')):
                    form = open_creation_form(page, labels, operation_type)
                    form_box = measure_box(form)
                    assert_inside_window(page, form)
                    cancel_box = measure_box(form.get_by_role('button', name=labels['cancel'], exact=True))
                    assert form_box['x'] + form_box['width'] - (cancel_box['x'] + cancel_box['width']) <= 24 and cancel_box['y'] - form_box['y'] <= 24, \
                        ('the close control is not in the top right corner', form_box, cancel_box)
                    assert min(cancel_box['width'], cancel_box['height']) >= 24
                    source_field = form.get_by_role('textbox', name=labels['source'])
                    reason_field = form.get_by_role('textbox', name=labels['reason'])
                    assert measure_box(source_field)['y'] < measure_box(reason_field)['y']
                    if operation_type == 'move':
                        destination_field = form.get_by_role('textbox', name=labels['destination'])
                        source_box, destination_box = measure_box(source_field), measure_box(destination_field)
                        assert source_box['y'] + source_box['height'] <= destination_box['y'], 'the source is not above the destination'
                        fill_form(form, labels, home.directory / 'quarterly-drafts' / 'brief.txt', 'File the brief', home.directory / 'submitted-and-sent' / 'brief.txt')
                        direction_mark = form.get_by_role('img', name=labels['moveDirection'], exact=True)
                        expect(direction_mark).to_be_visible()
                        mark_box = measure_box(direction_mark)
                        assert source_box['y'] <= mark_box['y'] and mark_box['y'] + mark_box['height'] <= destination_box['y'] + destination_box['height'], \
                            ('the mark is not between the two fields', source_box, mark_box, destination_box)
                        assert contrast_ratio(read_style(direction_mark, 'color'), direction_mark.evaluate(SURFACE_BEHIND)) >= 3
                    else:
                        fill_form(form, labels, home.directory / 'quarterly-drafts', 'Remove the drafts')
                    submit_control = form.get_by_role('button', name=labels[submit_name], exact=True)
                    expect(submit_control).to_be_enabled()
                    assert submit_control.inner_text().strip() == '', 'the submit control is not an icon button'
                    submit_control.hover()
                    expect_tooltip(page, labels[submit_name])
                    form.get_by_role('button', name=labels['cancel'], exact=True).click()
                    expect(form).to_have_count(0)
        assert home.run_saferm('list') == []
    print('PASS: a creation form has its close control in the corner, the source above the destination with a lasting mark between them, a named icon to submit, and fits the minimum window')


def dialogs_follow_scheme(desktop):
    """Open the dialogs in both color schemes and check their bounds, text contrast, and background
    colors. Check that the replacement question wraps the full path once."""
    # Kind: permanent.
    labels = desktop.labels
    with desktop.make_home('dialog-schemes') as home:
        home.configure([])
        original_path = home.copy_document(LONG_PARENT + '/tax  returns/' + LONG_NAME)
        deleted_action = home.run_saferm('delete', str(original_path), 'Remove the original')
        original_path.write_bytes(cli_baseline.occupant_bytes())
        page = home.open()
        surfaces = {}
        for color_scheme in COLOR_SCHEMES:
            show_window(page, 'minimum', color_scheme)
            delete_form = open_creation_form(page, labels, 'delete')
            delete_form.get_by_role('textbox', name=labels['source']).fill(str(original_path))
            record_surface(page, surfaces, 'form', delete_form, delete_form.get_by_role('textbox', name=labels['source']))
            delete_form.get_by_role('button', name=labels['cancel'], exact=True).click()

            page.get_by_role('complementary').get_by_role('button', name=labels['maintenance'], exact=True).click()
            cleanup_dialog = page.get_by_role('dialog', name=labels['maintenance'])
            record_surface(page, surfaces, 'cleanup', cleanup_dialog, cleanup_dialog.get_by_text(labels['cleanupDescription'], exact=True))
            page.keyboard.press('Escape')

            history_row = find_row(page, labels, deleted_action['id'])
            history_row.get_by_role('checkbox').check()
            page.get_by_role('button', name=format_text(labels['purgeSelected'], count=1), exact=True).click()
            purge_dialog = page.get_by_role('dialog', name=labels['purgeTitle'])
            record_surface(page, surfaces, 'purge', purge_dialog, purge_dialog.get_by_text(labels['purgeDescription'], exact=True))
            assert purge_dialog.inner_text().count(LONG_NAME) == 1
            page.keyboard.press('Escape')
            history_row.get_by_role('checkbox').uncheck()

            restore_control = history_row.get_by_role('button', name=labels['restore'], exact=True)
            restore_control.hover()
            expect_tooltip(page, labels['restore'])
            restore_control.click()
            restore_dialog = page.get_by_role('dialog', name=labels['restoreTitle'])
            record_surface(page, surfaces, 'restore', restore_dialog, restore_dialog.get_by_text(labels['restoreDescription'], exact=True))
            expect(page.get_by_role('tooltip')).to_have_count(0)
            restore_dialog.get_by_role('button', name=labels['restore'], exact=True).click()
            question = page.get_by_role('dialog', name=labels['confirmationTitle'])
            path_holder = question.get_by_text(LONG_NAME, exact=True).locator('xpath=..')
            assert path_holder.inner_text().replace('\n', '') == str(original_path), path_holder.inner_text()
            assert question.inner_text().replace('\n', '').count(str(original_path)) == 1
            assert measure_box(path_holder)['height'] > 1.5 * float(read_style(path_holder, 'lineHeight')[:-2]), 'the long path does not wrap'
            record_surface(page, surfaces, 'question', question, path_holder)
            assert question.evaluate('element => element.scrollWidth <= element.clientWidth + 1'), 'the question is cut off'
            cancel_control = question.get_by_role('button', name=labels['cancel'], exact=True)
            confirm_control = question.get_by_role('button', name=labels['confirm'], exact=True)
            expect(cancel_control).to_be_focused()
            assert read_style(cancel_control, 'backgroundColor') != read_style(confirm_control, 'backgroundColor'), 'Yes is drawn like Cancel'
            cancel_control.click()
            expect(question).to_have_count(0)
        for dialog_name, dialog_surfaces in surfaces.items():
            assert len(dialog_surfaces) == len(COLOR_SCHEMES), ('a dialog keeps one surface in both schemes', dialog_name, dialog_surfaces)
        assert home.view(deleted_action['id'])['status'] == 1 and original_path.read_bytes() == cli_baseline.occupant_bytes()
    print('PASS: every dialog follows the color scheme with readable text, fits the minimum window, and a question holds its wrapped path once')


def typeface_license(desktop):
    """Fetch the font license from the running app and verify its contents against the bundled license
    and copyright notice."""
    # Kind: permanent.
    license_file = REPOSITORY / 'frontend' / 'public' / 'licenses' / 'source-sans-3.txt'
    with desktop.make_home('typeface-license') as home:
        home.configure([])
        home.open()
        with urllib.request.urlopen(home.address + 'licenses/' + license_file.name, timeout=10) as response:
            carried_license = response.read().decode()
        assert carried_license == license_file.read_text(), 'the app does not carry the license of its typeface as the repository holds it'
        assert 'SIL OPEN FONT LICENSE Version 1.1' in carried_license and 'Adobe' in carried_license, 'the license does not name itself or the holder of the copyright'
    print('PASS: the app carries the copyright notice and the license of its bundled typeface')


def open_browser(playwright):
    """Launch Chromium and return the browser instance for the desktop checks."""
    return playwright.chromium.launch()


if __name__ == '__main__':
    with sync_playwright() as playwright:
        browser = open_browser(playwright)
        desktop = Desktop(*sys.argv[1:], browser)
        list_order_and_pages(desktop)
        decisions_from_list(desktop)
        restore_from_list(desktop)
        purge_checked(desktop)
        history_cleanup(desktop)
        retention_and_reset(desktop)
        history_rows(desktop)
        review_launch(desktop)
        request_forms(desktop)
        move_replacement(desktop)
        restore_replacement(desktop)
        restore_protected_occupant(desktop)
        linked_decision_launch(desktop)
        failed_decision_launch(desktop)
        unrecorded_failures(desktop)
        reported_failures(desktop)
        command_line_settings(desktop)
        version_and_documentation(desktop)
        list_columns(desktop)
        id_column(desktop)
        list_paths(desktop)
        list_controls(desktop)
        sidebar_creation(desktop)
        new_operation_control(desktop)
        new_operation_group(desktop)
        open_group_closes(desktop)
        record_details(desktop)
        focus_indicators(desktop)
        creation_forms(desktop)
        dialogs_follow_scheme(desktop)
        typeface_license(desktop)
        browser.close()
