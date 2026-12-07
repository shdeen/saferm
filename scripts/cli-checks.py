#!/usr/bin/env python3
"""Run the permanent checks against a supplied SafeRM binary.

- Recoverable deletes, moves, restores, replacements, and moves into a directory.
- Consent and approval for the observed item, independent reviews, linked decisions,
  pending notifications, and exit statuses for unfinished requests.
- History recording and transfer failures, action IDs, and operation without the GUI.
- Trash, retention, list, and notification settings, including defaults and invalid
  values. Review checks cover folders and malformed patterns.
- Text and JSON results, list limits, diagnostics, help, version, and invocation
  without a command.

The checks copy the supplied document into test homes under the requested directory.
Notification checks use a local TCP listener. The caller retains the test directory.
"""
from datetime import datetime, timedelta, timezone
import json
import os
from pathlib import Path
import pty
import queue
import re
import shutil
import socket
import sqlite3
import subprocess
import sys
import threading
import time
import tomllib


class Commands:
    """Run SafeRM commands against a shared test home and source document."""
    def __init__(self, binary, directory, document):
        """Create the test home, resolve the CLI and source document paths, and load the messages used
        to check command output."""
        self.binary = str(Path(binary).resolve(strict=True))
        self.directory = Path(directory).resolve()
        self.directory.mkdir(parents=True, exist_ok=False)
        self.document = Path(document).resolve(strict=True)
        self.environment = dict(os.environ, HOME=str(self.directory), USERPROFILE=str(self.directory))
        catalog_path = Path(__file__).resolve().parents[1] / 'internal' / 'appstrings' / 'app-strings.toml'
        self.catalog = tomllib.loads(catalog_path.read_text())

    def invoke(self, *arguments, answer='', exit_code=0):
        """Run the supplied command with JSON output and the supplied answer on standard input. Return
        the completed process after checking its exit status."""
        process = subprocess.run([self.binary, arguments[0], '--json', *arguments[1:]],
                                 env=self.environment, input=answer, capture_output=True, text=True, timeout=10)
        assert process.returncode == exit_code, (arguments, process.returncode, process.stdout, process.stderr)
        return process

    def run(self, *arguments, answer='', exit_code=0):
        """Run the JSON command with the supplied answer, check its exit status, and decode its result."""
        return self.printed_json(self.invoke(*arguments, answer=answer, exit_code=exit_code))

    def printed_json(self, process):
        """Return the JSON that a command wrote to standard output. A delete, move, dispose, or
        restore result that holds one action and nothing else is returned as that action."""
        parsed_output = json.loads(process.stdout)
        holds_one_action = (isinstance(parsed_output, dict) and list(parsed_output) == ['actions']
                            and len(parsed_output['actions']) == 1)
        if process.args[1] in ('delete', 'move', 'dispose', 'restore') and holds_one_action:
            return parsed_output['actions'][0]
        return parsed_output

    def source(self, name):
        """Copy the source document to the named path in the test home and return that path."""
        source = self.directory / name
        shutil.copyfile(self.document, source)
        return source

    def configure(self, review):
        """Write the review patterns, test trash path, and 30-day retention period to the test
        configuration."""
        settings = self.directory / '.saferm'
        settings.mkdir(exist_ok=True)
        (settings / 'config.toml').write_text(
            'trash-path = ' + json.dumps(str(self.directory / 'trash')) + '\n'
            'retain-period = 30\nrequire-review = ' + json.dumps(review) + '\n')


def json_documents(written_text):
    """Decode consecutive JSON documents from the supplied text and return them in order."""
    decoder, documents, remaining_text = json.JSONDecoder(), [], written_text.strip()
    while remaining_text:
        document, document_end = decoder.raw_decode(remaining_text)
        documents.append(document)
        remaining_text = remaining_text[document_end:].strip()
    return documents


def restore_pending_text(commands, pending_delete):
    """Return the diagnostic of a restore that waits for the pending delete of its occupant."""
    return (commands.catalog['error']['restorePendingDetail']
            .replace('%w', commands.catalog['error']['restorePending'])
            .replace('%d', str(pending_delete['id'])).replace('%q', '"' + pending_delete['reviewRule'] + '"'))


def baseline(commands):
    """Check recoverable deletes and moves, including approval and denial of a protected delete, in
    the test home."""
    commands.configure([])
    source = commands.source('document')
    deleted = commands.run('delete', str(source), 'Remove obsolete document')
    assert deleted['status'] == 1 and not source.exists()
    restored = commands.run('restore', str(deleted['id']))
    assert restored['status'] == 4 and source.read_bytes() == commands.document.read_bytes()
    commands.configure([str(source)])
    pending = commands.run('delete', str(source), 'Request document removal', exit_code=1)
    assert pending['status'] == 2 and source.exists()
    denied = commands.run('dispose', str(pending['id']), 'deny')
    assert denied['status'] == 3 and source.read_bytes() == commands.document.read_bytes()
    pending = commands.run('delete', str(source), 'Request document removal', exit_code=1)
    approved = commands.run('dispose', str(pending['id']), 'approve')
    assert approved['status'] == 1 and not source.exists()
    commands.run('restore', str(pending['id']))
    commands.configure([])
    destination = commands.directory / 'moved-document'
    moved = commands.run('move', str(source), str(destination), 'Relocate document')
    assert moved['status'] == 1 and destination.read_bytes() == commands.document.read_bytes()
    commands.run('restore', str(moved['id']))
    assert source.read_bytes() == commands.document.read_bytes() and not destination.exists()
    print('PASS: delete, move, restore, rule-based approval and denial without SafeRM Notify')


def completed_record(commands):
    """Capture the first history insert for a delete and a move and check that each records a
    completed action."""
    # Kind: permanent.
    commands.configure([])
    commands.run('list')
    database_path = commands.directory / '.saferm' / 'saferm.sqlite'
    with sqlite3.connect(database_path) as database:
        database.executescript('''
            CREATE TABLE initial_outcomes (status INTEGER, resolved_at TEXT, in_progress INTEGER);
            CREATE TRIGGER capture_outcome AFTER INSERT ON actions BEGIN
                INSERT INTO initial_outcomes VALUES (NEW.status, NEW.resolved_at, NEW.in_progress);
            END;
        ''')
    for operation in ('delete', 'move'):
        source = commands.source(operation + '-document')
        arguments = [operation, str(source)]
        if operation == 'move':
            arguments.append(str(commands.directory / 'destination-document'))
        action = commands.run(*arguments, 'Remove obsolete document')
        assert action['status'] == 1 and not source.exists(), action
    with sqlite3.connect(database_path) as database:
        outcomes = database.execute('SELECT status, resolved_at, in_progress FROM initial_outcomes').fetchall()
    assert len(outcomes) == 2 and all(status == 1 and resolved and not busy for status, resolved, busy in outcomes), outcomes
    print('PASS: ordinary history is created with the completed outcome')


def occupied_move_question(commands):
    """Check that leaving a replacement move unanswered preserves both files and the existing history."""
    # Kind: permanent.
    commands.configure([])
    source = commands.source('refused-move-source')
    destination = commands.source('refused-move-destination')
    occupant_bytes = (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()
    destination.write_bytes(occupant_bytes)
    previous_history = commands.run('list')
    process = commands.invoke('move', str(source), str(destination), 'Relocate document', exit_code=1)
    assert json.loads(process.stdout)['notice'] == commands.catalog['notice']['canceled'], process
    assert json.loads(process.stderr)['path'] == str(destination), process
    assert source.read_bytes() == commands.document.read_bytes()
    assert destination.read_bytes() == occupant_bytes
    assert commands.run('list') == previous_history
    print('PASS: an unanswered move to an occupied destination changes nothing')


def execution_before_recording(commands):
    """Install a trigger that rejects new history records and verify that an ordinary delete or move
    has already transferred the file when the insert fails."""
    # Kind: permanent.
    database_path = commands.directory / '.saferm' / 'saferm.sqlite'
    with sqlite3.connect(database_path) as database:
        recorded_count = database.execute('SELECT COUNT(*) FROM actions').fetchone()[0]
        database.executescript('''
            CREATE TRIGGER reject_record BEFORE INSERT ON actions BEGIN
                SELECT RAISE(FAIL, 'verification rejects recording');
            END;
        ''')
    for operation in ('delete', 'move'):
        source = commands.source(operation + '-unrecorded-document')
        arguments = [operation, '--json', str(source)]
        destination = commands.directory / 'unrecorded-destination-document'
        if operation == 'move':
            arguments.append(str(destination))
        previous_trash = set((commands.directory / 'trash').iterdir())
        process = subprocess.run([commands.binary, *arguments, 'Remove obsolete document'],
                                 env=commands.environment, capture_output=True, text=True, timeout=10)
        assert process.returncode != 0, process.stdout
        assert not source.exists(), (operation, process.stdout, process.stderr)
        if operation == 'move':
            assert destination.read_bytes() == commands.document.read_bytes()
        else:
            added_trash = set((commands.directory / 'trash').iterdir()) - previous_trash
            assert len(added_trash) == 1
            assert added_trash.pop().read_bytes() == commands.document.read_bytes()
    with sqlite3.connect(database_path) as database:
        assert database.execute('SELECT COUNT(*) FROM actions').fetchone()[0] == recorded_count
    print('PASS: delete and move execute before a rejected history insertion')


def request_push(commands):
    """Listen for a pending delete's ID and token, then close the listener and check that the CLI can
    still deny the request."""
    # Kind: permanent.
    commands.configure([])
    source = commands.source('review-document')
    commands.configure([str(source)])
    with socket.socket() as listener:
        listener.bind(('127.0.0.1', 0))
        listener.listen()
        listener.settimeout(1)
        address = '127.0.0.1:' + str(listener.getsockname()[1])
        endpoint = commands.directory / '.saferm' / 'notifications.json'
        endpoint.write_text(json.dumps({'address': address, 'token': 'test-token'}))
        pending = commands.run('delete', str(source), 'Request document removal', exit_code=1)
        connection, _ = listener.accept()
        with connection:
            message = json.load(connection.makefile())
        assert message == {'id': pending['id'], 'token': 'test-token'}, message
        assert commands.run('view', str(message['id']))['status'] == 2 and source.exists()
    denied = commands.run('dispose', str(pending['id']), 'deny')
    assert denied['status'] == 3 and source.exists()
    print('PASS: request pushed after saving; manual denial works without SafeRM Notify')


def unreused_ids(commands):
    """Remove an orphaned move from history and check that the next recorded action receives a higher
    ID."""
    # Kind: permanent.
    commands.configure([])
    kept = commands.run('delete', str(commands.source('kept-document')), 'Remove obsolete document')
    destination = commands.directory / 'orphaned-destination-document'
    orphaned = commands.run('move', str(commands.source('orphaned-document')), str(destination), 'Relocate document')
    assert orphaned['id'] > kept['id'], (kept, orphaned)
    destination.rename(commands.directory / 'relocated-document')
    cleaned = commands.run('cleanup', '--orphans')
    assert cleaned['removed'] == [orphaned['id']], cleaned
    later = commands.run('delete', str(commands.source('later-document')), 'Remove obsolete document')
    assert later['id'] > orphaned['id'], (orphaned, later)
    print('PASS: an ID removed by cleanup is never issued again')


def restore_preservation(commands):
    """Check that a declined restore preserves both items and that a confirmed restore records the
    occupant as a recoverable delete."""
    # Kind: permanent.
    for original_type in ('delete', 'move'):
        commands.configure([])
        source = commands.source(original_type + '-restore-source')
        arguments = [original_type, str(source)]
        if original_type == 'move':
            arguments.append(str(commands.directory / 'restore-moved-document'))
        original = commands.run(*arguments, 'Retain original document')
        occupant_bytes = (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()
        source.write_bytes(occupant_bytes)
        before_confirmation = commands.run('list')
        for answer in ('n\n', '', 'yes'):
            refused = commands.invoke('restore', str(original['id']), answer=answer, exit_code=1)
            assert json.loads(refused.stdout)['notice'] == commands.catalog['notice']['canceled'], refused
            assert json.loads(refused.stderr)['path'] == original['source'], refused.stderr
            assert commands.run('list') == before_confirmation
            assert source.read_bytes() == occupant_bytes
        restored = commands.run('restore', str(original['id']), answer='y\n')
        assert len(restored['actions']) == 2, restored
        saved_occupant, restored_original = restored['actions']
        assert saved_occupant['type'] == 'delete' and saved_occupant['status'] == 1
        assert str(original['id']) in saved_occupant['reason']
        assert restored_original['id'] == original['id'] and restored_original['status'] == 4
        assert source.read_bytes() == commands.document.read_bytes()
        trash_item = commands.directory / 'trash' / saved_occupant['trashID']
        assert trash_item.read_bytes() == occupant_bytes
        assert commands.run('view', str(saved_occupant['id'])) == saved_occupant
    print('PASS: confirmed restore preserves the occupant in recorded recoverable trash')


def restore_review(commands):
    """Force a restore over a protected occupant and check that approving its delete permits a
    separate restore."""
    # Kind: permanent.
    commands.configure([])
    source = commands.source('protected-restore-source')
    original = commands.run('delete', str(source), 'Retain original document')
    occupant_bytes = (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()
    source.write_bytes(occupant_bytes)
    commands.configure([str(source)])
    pending_process = commands.invoke('restore', '--force', str(original['id']), exit_code=1)
    pending_delete = commands.printed_json(pending_process)
    assert pending_delete['type'] == 'delete' and pending_delete['status'] == 2
    assert json.loads(pending_process.stderr)['error'] == restore_pending_text(commands, pending_delete), pending_process.stderr
    assert commands.run('view', str(original['id'])) == original
    assert source.read_bytes() == occupant_bytes
    commands.run('dispose', str(pending_delete['id']), 'approve')
    restored = commands.run('restore', str(original['id']))
    assert restored['status'] == 4 and source.read_bytes() == commands.document.read_bytes()
    assert (commands.directory / 'trash' / pending_delete['trashID']).read_bytes() == occupant_bytes
    print('PASS: occupant review survives force and leaves the original restore available')


def restore_recording_failures(commands):
    """Reject history writes at three stages of a restore and check the reported actions, recovery
    paths, and file contents after each failure."""
    # Kind: permanent.
    commands.configure([])
    for failure_at in ('occupant', 'claim', 'outcome'):
        source = commands.source('restore-failure-' + failure_at)
        original = commands.run('delete', str(source), 'Retain original document')
        occupant_bytes = (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()
        source.write_bytes(occupant_bytes)
        statement = {
            'occupant': 'BEFORE INSERT ON actions',
            'claim': 'BEFORE UPDATE ON actions WHEN NEW.in_progress=1',
            'outcome': 'BEFORE UPDATE ON actions WHEN NEW.status=4',
        }[failure_at]
        database_path = commands.directory / '.saferm' / 'saferm.sqlite'
        with sqlite3.connect(database_path) as database:
            database.execute('CREATE TRIGGER reject_restore ' + statement +
                             " BEGIN SELECT RAISE(FAIL,'recording rejected by verification'); END")
        try:
            process = commands.invoke('restore', '--force', str(original['id']), exit_code=1)
            response = json.loads(process.stdout)
            affected_actions = response['actions'] if 'actions' in response else [response]
            saved_occupant = affected_actions[0]
            assert saved_occupant['type'] == 'delete' and saved_occupant['status'] == 1
            assert saved_occupant['id'] != original['id']
            assert (commands.directory / 'trash' / saved_occupant['trashID']).read_bytes() == occupant_bytes
            assert commands.catalog['error']['databaseWrite'] in process.stderr, process.stderr
            if failure_at == 'outcome':
                assert len(affected_actions) == 2 and affected_actions[1]['id'] == original['id']
                assert source.read_bytes() == commands.document.read_bytes()
            else:
                assert not source.exists()
                assert commands.run('view', str(original['id'])) == original
                assert (commands.directory / 'trash' / original['trashID']).read_bytes() == commands.document.read_bytes()
            if failure_at == 'occupant':
                assert saved_occupant['id'] == 0 and commands.catalog['error']['databaseResult'] in process.stderr
            else:
                assert commands.run('view', str(saved_occupant['id'])) == saved_occupant
        finally:
            with sqlite3.connect(database_path) as database:
                database.execute('DROP TRIGGER reject_restore')
    print('PASS: restore recording errors expose partial results and retained contents')


def move_replacement(commands, listener):
    """Check that a confirmed replacement move preserves the occupant and records both actions with
    their request metadata. Check the listener for unexpected notifications."""
    # Kind: permanent.
    commands.configure([])
    source = commands.source('replacement-source')
    destination = commands.directory / 'replacement-destination'
    occupant_bytes = (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()
    destination.write_bytes(occupant_bytes)
    previous_history = commands.run('list')
    for answer in ('n\n', '', 'yes'):
        refused = commands.invoke('move', str(source), str(destination), 'Relocate document', answer=answer, exit_code=1)
        assert json.loads(refused.stdout)['notice'] == commands.catalog['notice']['canceled']
        assert json.loads(refused.stderr)['path'] == str(destination)
        assert commands.run('list') == previous_history
        assert source.read_bytes() == commands.document.read_bytes() and destination.read_bytes() == occupant_bytes
    replaced = commands.run('move', '--requester', 'Agent', '--description', 'Document relocation',
                            str(source), str(destination), 'Relocate document', answer='y\n')
    assert len(replaced['actions']) == 2, replaced
    moved, deleted = replaced['actions']
    assert moved['type'] == 'move' and deleted['type'] == 'delete'
    assert 0 < moved['id'] < deleted['id'] and moved['blockerID'] == deleted['id']
    assert moved['status'] == deleted['status'] == 1
    assert all(action['reason'] == 'Relocate document' and action['requester'] == 'Agent'
               and action['description'] == 'Document relocation' for action in replaced['actions'])
    assert not source.exists() and destination.read_bytes() == commands.document.read_bytes()
    assert (commands.directory / 'trash' / deleted['trashID']).read_bytes() == occupant_bytes
    assert commands.run('view', str(moved['id'])) == moved and commands.run('view', str(deleted['id'])) == deleted
    assert_notifications(listener, [])
    print('PASS: replacement consent, ordered history, metadata, and recoverable contents')


def move_review(commands, listener):
    """Exercise the source and occupant review rules independently and check which actions wait, which
    files move, and which pending IDs reach the listener."""
    # Kind: permanent.
    for source_review, occupant_review in ((False, True), (True, False), (True, True)):
        name = f'review-{source_review}-{occupant_review}'
        source = commands.source(name + '-source')
        destination = commands.directory / (name + '-destination')
        occupant_bytes = (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()
        destination.write_bytes(occupant_bytes)
        rules = ([str(source)] if source_review else []) + ([str(destination)] if occupant_review else [])
        commands.configure(rules)
        replaced = commands.run('move', '-f', str(source), str(destination), 'Relocate document', exit_code=1)
        moved, deleted = replaced['actions']
        assert 0 < moved['id'] < deleted['id'] and moved['blockerID'] == deleted['id']
        assert moved['status'] == 2 and bool(moved.get('reviewRule')) == source_review
        assert deleted['status'] == (2 if occupant_review else 1)
        assert bool(deleted.get('reviewRule')) == occupant_review
        assert source.read_bytes() == commands.document.read_bytes()
        assert_notifications(listener, ([deleted['id']] if occupant_review else []) + [moved['id']])
        if occupant_review:
            assert destination.read_bytes() == occupant_bytes
            commands.run('dispose', str(deleted['id']), 'approve')
        current_move = commands.run('view', str(moved['id']))
        assert current_move['status'] == (2 if source_review else 1)
        if source_review:
            assert not destination.exists() and source.read_bytes() == commands.document.read_bytes()
            commands.run('dispose', str(moved['id']), 'approve')
        assert not source.exists() and destination.read_bytes() == commands.document.read_bytes()
        assert (commands.directory / 'trash' / deleted['trashID']).read_bytes() == occupant_bytes
        assert_notifications(listener, [])
    print('PASS: independent source and occupant review, direct approval, and pending-only notifications')


def move_linked_decisions(commands, listener):
    """Check the consent prompt, linked records, file contents, and notifications when a move and its
    blocking delete are approved or denied together."""
    # Kind: permanent.
    for source_review in (False, True):
        for decision in ('approve', 'deny'):
            name = f'combined-{source_review}-{decision}'
            source = commands.source(name + '-source')
            destination = commands.directory / (name + '-destination')
            occupant_bytes = (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()
            destination.write_bytes(occupant_bytes)
            commands.configure([str(destination)] + ([str(source)] if source_review else []))
            replaced = commands.run('move', '--force', str(source), str(destination), 'Relocate document', exit_code=1)
            moved, deleted = replaced['actions']
            assert_notifications(listener, [deleted['id'], moved['id']])
            previous_history = commands.run('list')
            for answer in ('n\n', ''):
                refused = commands.invoke('dispose', str(moved['id']), decision, answer=answer, exit_code=1)
                question = json.loads(refused.stderr)
                assert question['moveID'] == moved['id'] and question['blockerID'] == deleted['id']
                assert question['path'] == str(destination)
                assert str(moved['id']) in question['prompt'] and str(deleted['id']) in question['prompt']
                assert str(destination) in question['prompt']
                assert json.loads(refused.stdout)['notice'] == commands.catalog['notice']['canceled']
                assert commands.run('list') == previous_history
                assert source.read_bytes() == commands.document.read_bytes() and destination.read_bytes() == occupant_bytes
            decided = commands.run('dispose', str(moved['id']), decision, answer='yes\n')
            assert len(decided['actions']) == 2 and {action['id'] for action in decided['actions']} == {moved['id'], deleted['id']}
            status = 1 if decision == 'approve' else 3
            for action in decided['actions']:
                assert action['status'] == status and action['decision'] == decision and action['resolvedAt']
                assert commands.run('view', str(action['id'])) == action
            if decision == 'approve':
                assert not source.exists() and destination.read_bytes() == commands.document.read_bytes()
                assert (commands.directory / 'trash' / deleted['trashID']).read_bytes() == occupant_bytes
            else:
                assert source.read_bytes() == commands.document.read_bytes() and destination.read_bytes() == occupant_bytes
                denied_move = commands.run('view', str(moved['id']))
                assert str(deleted['id']) in denied_move['failure']
            assert_notifications(listener, [])
    print('PASS: combined approval and denial require explicit consent for both actions')


def move_delete_denial(commands, listener):
    """Check that denying the blocking delete also denies the move and preserves both files, including
    after an approval fails because the occupant has moved."""
    # Kind: permanent.
    for missing_occupant in (False, True):
        source = commands.source(f'denied-{missing_occupant}-source')
        destination = commands.source(f'denied-{missing_occupant}-destination')
        commands.configure([str(destination)])
        replaced = commands.run('move', '--force', str(source), str(destination), 'Relocate document', exit_code=1)
        moved, deleted = replaced['actions']
        assert_notifications(listener, [deleted['id'], moved['id']])
        if missing_occupant:
            destination.rename(destination.with_suffix('.retained'))
            previous_history = commands.run('list')
            refused = commands.invoke('dispose', str(moved['id']), 'approve', answer='y\n', exit_code=1)
            assert commands.catalog['error']['fileInspect'] in refused.stderr
            assert commands.run('list') == previous_history
        denied = commands.run('dispose', str(deleted['id']), 'deny')
        assert len(denied['actions']) == 2
        assert all(action['status'] == 3 and action['decision'] == 'deny' and action['resolvedAt'] for action in denied['actions'])
        denied_move = commands.run('view', str(moved['id']))
        assert str(deleted['id']) in denied_move['failure']
        assert source.read_bytes() == commands.document.read_bytes()
        retained_destination = destination.with_suffix('.retained') if missing_occupant else destination
        assert retained_destination.read_bytes() == commands.document.read_bytes()
        assert_notifications(listener, [])
    print('PASS: direct delete denial closes its move, including after a refused approval')


def move_transfer_failure(commands, listener):
    """Prevent trash creation and check that the replacement records a failed delete and a denied
    move, preserves both files, and sends no notification."""
    # Kind: permanent.
    commands.configure([])
    source = commands.source('failed-transfer-source')
    destination = commands.source('failed-transfer-destination')
    parent = commands.directory / 'restricted-trash-parent'
    parent.mkdir()
    trash = parent / 'trash'
    (commands.directory / '.saferm' / 'config.toml').write_text('trash-path = ' + json.dumps(str(trash)) + '\n')
    previous_mode = parent.stat().st_mode
    if os.name == 'nt':
        subprocess.run(['icacls', str(parent), '/deny', '*S-1-1-0:(AD)'], check=True, capture_output=True, text=True)
    else:
        parent.chmod(0o500)
    try:
        try:
            (parent / 'permission-probe').mkdir()
        except PermissionError:
            pass
        else:
            raise AssertionError('Test permissions did not prevent directory creation')
        failed = commands.run('move', '--force', str(source), str(destination), 'Relocate document', exit_code=1)
        moved, deleted = failed['actions']
        assert moved['status'] == 3 and moved['decision'] == 'deny' and moved['resolvedAt']
        assert deleted['status'] == 6 and deleted['failure'] and deleted['resolvedAt']
        assert moved['blockerID'] == deleted['id'] and str(deleted['id']) in moved['failure']
        assert source.read_bytes() == destination.read_bytes() == commands.document.read_bytes()
        assert not trash.exists()
        assert commands.run('view', str(moved['id'])) == moved and commands.run('view', str(deleted['id'])) == deleted
        assert_notifications(listener, [])
    finally:
        if os.name == 'nt':
            subprocess.run(['icacls', str(parent), '/remove:d', '*S-1-1-0'], check=True, capture_output=True, text=True)
        else:
            parent.chmod(previous_mode)
        commands.configure([])
    print('PASS: failed trash creation preserves both items and records failed delete plus denied move')


def move_repeated_destination(commands, listener):
    """Request two moves to the same occupied path. Check that approving one changes the occupant and
    prevents approval of the other in either order."""
    # Kind: permanent.
    for reverse in (False, True):
        sources = [commands.source(f'repeated-{reverse}-{index}') for index in range(2)]
        sources[1].write_bytes((Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes())
        source_bytes = [source.read_bytes() for source in sources]
        destination = commands.directory / f'repeated-{reverse}-destination'
        occupant_bytes = (Path(__file__).resolve().parents[1] / 'go.mod').read_bytes()
        destination.write_bytes(occupant_bytes)
        commands.configure([str(destination)])
        pairs = [commands.run('move', '--force', str(source), str(destination), 'Relocate document', exit_code=1)['actions'] for source in sources]
        assert len({action['id'] for pair in pairs for action in pair}) == 4
        assert all(action['status'] == 2 for pair in pairs for action in pair)
        assert_notifications(listener, [action['id'] for pair in pairs for action in (pair[1], pair[0])])
        assert destination.read_bytes() == occupant_bytes
        order = [1, 0] if reverse else [0, 1]
        moved, deleted = pairs[order[0]]
        commands.run('dispose', str(deleted['id']), 'approve')
        assert commands.run('view', str(moved['id']))['status'] == 1
        assert destination.read_bytes() == source_bytes[order[0]] and not sources[order[0]].exists()
        assert (commands.directory / 'trash' / deleted['trashID']).read_bytes() == occupant_bytes
        waiting_move, waiting_delete = pairs[order[1]]
        refused = commands.invoke('dispose', str(waiting_delete['id']), 'approve', exit_code=1)
        assert commands.catalog['error']['fileChanged'] in refused.stderr, refused.stderr
        assert destination.read_bytes() == source_bytes[order[0]] and sources[order[1]].read_bytes() == source_bytes[order[1]]
        assert not (commands.directory / 'trash' / waiting_delete['trashID']).exists()
        assert [commands.run('view', str(action['id']))['status'] for action in (waiting_move, waiting_delete)] == [2, 2]
        denied = commands.run('dispose', str(waiting_delete['id']), 'deny')
        assert {action['id']: action['status'] for action in denied['actions']} == {waiting_move['id']: 3, waiting_delete['id']: 3}, denied
        assert_notifications(listener, [])
    print('PASS: of two moves to one destination, approval replaces the requested occupant once and refuses the other')


def move_recording_failure(commands, listener):
    """Reject the linked history insert and check that the CLI reports the retained occupant, leaves
    the source in place, and sends no notification."""
    # Kind: permanent.
    commands.configure([])
    source = commands.source('failed-pair-source')
    destination = commands.directory / 'failed-pair-destination'
    occupant_bytes = (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()
    destination.write_bytes(occupant_bytes)
    previous_history = commands.run('list')
    database_path = commands.directory / '.saferm' / 'saferm.sqlite'
    with sqlite3.connect(database_path) as database:
        database.execute("CREATE TRIGGER reject_pair BEFORE INSERT ON actions BEGIN SELECT RAISE(FAIL,'pair recording rejected'); END")
    try:
        failed = commands.invoke('move', '--force', str(source), str(destination), 'Relocate document', exit_code=1)
        deleted = commands.printed_json(failed)
        assert deleted['id'] == 0 and not deleted.get('blockerID') and 'actions' not in deleted
        assert deleted['type'] == 'delete' and deleted['status'] == 1
        assert commands.catalog['error']['databaseResult'] in failed.stderr
        assert commands.run('list') == previous_history
        assert source.read_bytes() == commands.document.read_bytes() and not destination.exists()
        assert (commands.directory / 'trash' / deleted['trashID']).read_bytes() == occupant_bytes
        assert_notifications(listener, [])
    finally:
        with sqlite3.connect(database_path) as database:
            database.execute('DROP TRIGGER reject_pair')
    print('PASS: failed pair persistence exposes recoverable contents without saving either record')


def move_preparation(commands, listener):
    """Check moves to a free path, to an overlapping path, and with a missing source at approval.
    Verify the file locations and notifications in each case."""
    # Kind: permanent.
    source = commands.source('empty-source')
    destination = commands.directory / 'empty-destination'
    settings = commands.directory / '.saferm' / 'config.toml'
    settings.write_text('require-review = []\n')
    moved = commands.run('move', str(source), str(destination), 'Relocate document')
    assert moved['status'] == 1 and not moved.get('blockerID')
    assert destination.read_bytes() == commands.document.read_bytes() and not source.exists()
    assert_notifications(listener, [])

    commands.configure([])
    directory = commands.directory / 'overlap-directory'
    directory.mkdir()
    source = commands.source('overlap-directory/source')
    previous_history = commands.run('list')
    refused = commands.invoke('move', '--force', str(source), str(directory), 'Relocate document', exit_code=1)
    assert commands.catalog['error']['fileOverlap'] in refused.stderr
    assert source.read_bytes() == commands.document.read_bytes() and commands.run('list') == previous_history
    assert_notifications(listener, [])

    source = commands.source('missing-move-source')
    destination = commands.source('missing-move-destination')
    commands.configure([str(source)])
    pair = commands.run('move', '--force', str(source), str(destination), 'Relocate document', exit_code=1)
    moved, deleted = pair['actions']
    assert moved['status'] == 2 and deleted['status'] == 1
    assert_notifications(listener, [moved['id']])
    retained_source = source.with_suffix('.retained')
    source.rename(retained_source)
    previous_history = commands.run('list')
    refused = commands.invoke('dispose', str(moved['id']), 'approve', exit_code=1)
    assert commands.catalog['error']['fileInspect'] in refused.stderr
    assert commands.run('list') == previous_history
    denied = commands.run('dispose', str(moved['id']), 'deny')
    assert denied['id'] == moved['id'] and denied['status'] == 3 and denied['decision'] == 'deny'
    assert retained_source.read_bytes() == (commands.directory / 'trash' / deleted['trashID']).read_bytes() == commands.document.read_bytes()
    assert_notifications(listener, [])
    print('PASS: empty moves, refused preparation, and missing approval sources retain their required outcomes')


def replacement_trash_location(commands, listener):
    """Check that replacing an occupant preserves access to trash when the trash path is direct, uses
    symbolic links, or has missing directories."""
    # Kind: permanent.
    for operation in ('move', 'restore'):
        for alias_layout in ('direct', 'through source', 'outside source'):
            for trash_exists in (False, True):
                commands.configure([])
                case_name = f'{operation}-retained-trash-{trash_exists}-{alias_layout}'
                moving_directory = commands.directory / (case_name + '-source')
                moving_directory.mkdir()
                commands.source(moving_directory.name + '/document')
                occupant_path = commands.directory / (case_name + '-destination')
                if operation == 'restore':
                    original = commands.run('move', str(moving_directory), str(occupant_path), 'Relocate document directory')
                    moving_directory, occupant_path = occupant_path, moving_directory
                    arguments = ['restore', '--force', str(original['id'])]
                else:
                    arguments = ['move', '--force', str(moving_directory), str(occupant_path), 'Replace document directory']
                occupant_bytes = (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()
                occupant_path.write_bytes(occupant_bytes)
                trash_directory = moving_directory / 'trash'
                if alias_layout == 'direct':
                    if trash_exists:
                        trash_directory.mkdir()
                else:
                    physical_trash = commands.directory / (case_name + '-trash')
                    physical_trash.mkdir()
                    intermediate_link = moving_directory / 'alias' if alias_layout == 'through source' else commands.directory / (case_name + '-alias')
                    intermediate_link.symlink_to(physical_trash, target_is_directory=True)
                    configured_link = commands.directory / (case_name + '-configured')
                    configured_link.symlink_to(intermediate_link, target_is_directory=True)
                    trash_directory = configured_link if trash_exists else configured_link / 'nested'
                settings = commands.directory / '.saferm' / 'config.toml'
                settings.write_text('trash-path = ' + json.dumps(str(trash_directory)) + '\nrequire-review = []\n')
                previous_history = commands.run('list')
                if alias_layout == 'outside source':
                    replaced = commands.run(*arguments)
                    deleted = next(action for action in replaced['actions'] if action['type'] == 'delete')
                    assert not moving_directory.exists()
                    assert (occupant_path / 'document').read_bytes() == commands.document.read_bytes()
                    assert (trash_directory / deleted['trashID']).read_bytes() == occupant_bytes
                    assert commands.run('view', str(deleted['id'])) == deleted
                    assert_notifications(listener, [])
                    continue
                refused = commands.invoke(*arguments, exit_code=1)
                assert not refused.stdout and commands.catalog['error']['fileOverlap'] in refused.stderr
                assert commands.run('list') == previous_history
                assert (moving_directory / 'document').read_bytes() == commands.document.read_bytes()
                assert occupant_path.read_bytes() == occupant_bytes
                if trash_exists:
                    assert list(trash_directory.iterdir()) == []
                else:
                    assert not trash_directory.exists()
                assert_notifications(listener, [])
    commands.configure([])
    print('PASS: move and restore preserve trash access through direct paths and symbolic-link chains')


def plain_output(commands, *arguments):
    """Run the binary without --json and return its completed process."""
    return subprocess.run([commands.binary, *arguments], env=commands.environment, capture_output=True, text=True, timeout=10)


def empty_builtin_list(commands):
    """Check that the default review list is empty and that deleting a dotfile without a configuration
    file uses the built-in trash directory."""
    # Kind: permanent.
    assert not (commands.directory / '.saferm' / 'config.toml').exists()
    source = commands.source('.sample')
    delete_action = commands.run('delete', str(source), 'Remove sample document')
    assert delete_action['status'] == 1 and 'reviewRule' not in delete_action, delete_action
    assert not source.exists()
    assert (commands.directory / '.saferm' / 'trash' / delete_action['trashID']).read_bytes() == commands.document.read_bytes()
    default_document = plain_output(commands, 'config', '--default')
    assert default_document.returncode == 0 and tomllib.loads(default_document.stdout)['require-review'] == [], default_document
    config_display = plain_output(commands, 'config')
    review_line = commands.catalog['config']['review'].split() + [commands.catalog['config']['empty']]
    assert config_display.returncode == 0 and review_line in [line.split() for line in config_display.stdout.splitlines()], config_display
    print('PASS: the built-in configuration lists no review patterns')


def omitted_or_blank_trash_path(commands):
    """Check that an omitted, empty, or whitespace-only trash path uses the default directory for
    deletes, restores, and move replacements."""
    # Kind: permanent.
    built_in = commands.run('config', '--default')['trashPath']
    built_in_directory = Path(str(commands.directory) + built_in[1:]) if built_in.startswith('~') else Path(built_in)
    occupant_bytes = (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()
    settings = commands.directory / '.saferm' / 'config.toml'
    settings.parent.mkdir(exist_ok=True)
    for label, document in (('omitted', 'require-review = []\n'),
                            ('empty', 'trash-path = ""\nrequire-review = []\n'),
                            ('blank', 'trash-path = "   "\nrequire-review = []\n')):
        settings.write_text(document)
        assert commands.run('config')['trashPath'] == built_in, label

        source = commands.source(label + '-trash-source')
        deleted = commands.run('delete', str(source), 'Remove document')
        assert deleted['status'] == 1 and Path(deleted['trashPath']) == built_in_directory, (label, deleted)
        assert (built_in_directory / deleted['trashID']).read_bytes() == commands.document.read_bytes() and not source.exists()
        restored = commands.run('restore', str(deleted['id']))
        assert restored['status'] == 4 and source.read_bytes() == commands.document.read_bytes(), (label, restored)

        destination = commands.directory / (label + '-trash-destination')
        destination.write_bytes(occupant_bytes)
        pair = commands.run('move', '--force', str(source), str(destination), 'Relocate document')
        moved, occupying = pair['actions']
        assert moved['status'] == 1 and occupying['status'] == 1, (label, pair)
        assert (built_in_directory / occupying['trashID']).read_bytes() == occupant_bytes, label
        assert destination.read_bytes() == commands.document.read_bytes() and not source.exists(), label
    settings.unlink()
    print('PASS: an omitted or blank trash-path uses the built-in trash directory')


def omitted_retain_period(shared_commands):
    """Check that omitting retention applies the default cleanup age and that omitting the review list
    leaves it unset."""
    # Kind: permanent.
    commands = Commands(shared_commands.binary, shared_commands.directory / 'retention-home', shared_commands.document)
    built_in_days = commands.run('config', '--default')['retainPeriod']
    settings = commands.directory / '.saferm' / 'config.toml'
    settings.parent.mkdir(exist_ok=True)
    settings.write_text('trash-path = "~/.saferm/trash"\n')
    configuration = commands.run('config')
    assert configuration['retainPeriod'] == built_in_days and configuration['requireReview'] is None, configuration

    restored_ids = []
    for name in ('expired-retention-document', 'retained-retention-document'):
        deleted = commands.run('delete', str(commands.source(name)), 'Remove document')
        assert commands.run('restore', str(deleted['id']))['status'] == 4
        restored_ids.append(deleted['id'])
    expired_id, retained_id = restored_ids
    now = datetime.now(timezone.utc)
    with sqlite3.connect(commands.directory / '.saferm' / 'saferm.sqlite') as database:
        for action_id, age in ((expired_id, timedelta(days=built_in_days, hours=1)),
                               (retained_id, timedelta(days=built_in_days, hours=-1))):
            database.execute('UPDATE actions SET resolved_at=? WHERE action_id=?',
                             ((now - age).strftime('%Y-%m-%dT%H:%M:%S.%fZ'), action_id))

    cleaned = commands.run('cleanup')
    assert expired_id in cleaned.get('removed', []) and retained_id not in cleaned.get('removed', []), cleaned
    assert commands.run('view', str(retained_id))['id'] == retained_id
    commands.invoke('view', str(expired_id), exit_code=1)
    settings.unlink()
    print('PASS: an omitted retain-period uses the built-in retention period; an omitted require-review stays unset')


# ANSI escape sequence for red foreground text in terminal diagnostics.
TERMINAL_RED = '\x1b[31m'


def invalid_value_text(commands, value):
    """Return the catalog diagnostic for the rejected setting value with whitespace removed."""
    return ''.join(commands.catalog['config']['invalidValue'].replace('{{.}}', value).split())


def assert_invalid_value_shown(commands, value):
    """Check that the piped text display of config shows the error for the value, without color codes."""
    display = plain_output(commands, 'config')
    assert display.returncode == 0, display
    assert invalid_value_text(commands, value) in ''.join(display.stdout.split()), display.stdout
    assert '\x1b[' not in display.stdout, display.stdout


def terminal_output(commands, *arguments):
    """Run the binary with standard output on a pseudo-terminal and return what it wrote there."""
    leader, follower = pty.openpty()
    process = subprocess.Popen([commands.binary, *arguments], env=commands.environment, stdout=follower,
                               stderr=subprocess.DEVNULL)
    os.close(follower)
    written = b''
    while True:
        try:
            chunk = os.read(leader, 65536)
        except OSError:
            break
        if not chunk:
            break
        written += chunk
    os.close(leader)
    assert process.wait(timeout=10) == 0, written
    return written.decode()


def invalid_retain_period(shared_commands):
    """Check that configuration reports an unusable retention period, substitutes the default, and
    still allows cleanup."""
    # Kind: permanent.
    commands = Commands(shared_commands.binary, shared_commands.directory / 'invalid-retention-home', shared_commands.document)
    built_in_days = commands.run('config', '--default')['retainPeriod']
    settings = commands.directory / '.saferm' / 'config.toml'
    settings.parent.mkdir(exist_ok=True)
    for written, shown in (('-5', '-5'), ('"thirty"', 'thirty'), ('1.5', '1.5')):
        settings.write_text('retain-period = ' + written + '\nrequire-review = []\n')
        configuration = commands.run('config')
        assert configuration['retainPeriod'] == built_in_days and configuration['invalidRetainPeriod'] == shown, configuration
        assert 'invalidTrashPath' not in configuration, configuration
        assert_invalid_value_shown(commands, shown)
        commands.run('cleanup')
    settings.unlink()
    print('PASS: a retain-period that cannot be applied is replaced by the built-in one and reported by config')


def invalid_trash_path(commands):
    """Check that configuration reports an unusable trash path and that deletes and replacements use
    the default trash without disturbing an obstructing file."""
    # Kind: permanent.
    built_in = commands.run('config', '--default')['trashPath']
    built_in_directory = Path(str(commands.directory) + built_in[1:]) if built_in.startswith('~') else Path(built_in)
    occupant_bytes = (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()
    settings = commands.directory / '.saferm' / 'config.toml'
    settings.parent.mkdir(exist_ok=True)

    settings.write_text('trash-path = 5\nrequire-review = []\n')
    configuration = commands.run('config')
    assert configuration['trashPath'] == built_in and configuration['invalidTrashPath'] == '5', configuration
    assert_invalid_value_shown(commands, '5')

    for nested in (False, True):
        label = 'nested-file-trash' if nested else 'file-trash'
        blocking_file = commands.source(label + '-blocker')
        configured = str(blocking_file / 'missing' / 'nested' if nested else blocking_file)
        settings.write_text('trash-path = ' + json.dumps(configured) + '\nrequire-review = []\n')
        configuration = commands.run('config')
        assert configuration['trashPath'] == built_in and configuration['invalidTrashPath'] == configured, configuration
        assert 'invalidRetainPeriod' not in configuration, configuration
        assert_invalid_value_shown(commands, configured)

        source = commands.source(label + '-source')
        deleted = commands.run('delete', str(source), 'Remove document')
        assert deleted['status'] == 1 and Path(deleted['trashPath']) == built_in_directory, (label, deleted)
        assert (built_in_directory / deleted['trashID']).read_bytes() == commands.document.read_bytes()

        source.write_bytes(occupant_bytes)
        restored, occupying = commands.run('restore', '--force', str(deleted['id']))['actions'][::-1]
        assert restored['status'] == 4 and occupying['status'] == 1, (label, restored, occupying)
        assert source.read_bytes() == commands.document.read_bytes()
        assert (built_in_directory / occupying['trashID']).read_bytes() == occupant_bytes

        destination = commands.directory / (label + '-destination')
        destination.write_bytes(occupant_bytes)
        moved, replaced = commands.run('move', '--force', str(source), str(destination), 'Replace document')['actions']
        assert moved['status'] == 1 and replaced['status'] == 1, (label, moved, replaced)
        assert (built_in_directory / replaced['trashID']).read_bytes() == occupant_bytes
        assert destination.read_bytes() == commands.document.read_bytes() and not source.exists()
        assert blocking_file.read_bytes() == commands.document.read_bytes(), label
    settings.unlink()
    print('PASS: a trash-path that cannot be applied is replaced by the built-in trash directory and reported by config')


def terminal_error_color(commands):
    """Check that configuration uses red for an invalid retention period on a terminal and omits red
    for a valid period."""
    # Kind: permanent.
    settings = commands.directory / '.saferm' / 'config.toml'
    settings.parent.mkdir(exist_ok=True)
    settings.write_text('retain-period = -5\nrequire-review = []\n')
    displayed = terminal_output(commands, 'config')
    assert TERMINAL_RED in displayed and invalid_value_text(commands, '-5') in ''.join(displayed.replace(TERMINAL_RED, '').replace('\x1b[0m', '').split()), displayed
    settings.write_text('retain-period = 5\nrequire-review = []\n')
    assert TERMINAL_RED not in terminal_output(commands, 'config')
    settings.unlink()
    print('PASS: config shows a replaced value in red on a terminal and no red for valid settings')


def place(commands, relative_path):
    """Copy the document to the relative path in the test home, creating parent directories, and
    return the new file's path."""
    (commands.directory / relative_path).parent.mkdir(parents=True, exist_ok=True)
    return commands.source(relative_path)


def assert_pending(commands, pattern, *arguments):
    """Run the request and return its pending action after checking the recorded pattern, the source,
    and any move destination."""
    source = Path(arguments[1])
    link_target = source.readlink() if source.is_symlink() else None
    source_bytes = None if link_target or source.is_dir() else source.read_bytes()
    action = commands.run(*arguments, exit_code=1)
    assert action['status'] == 2 and action.get('reviewRule') == pattern, (pattern, action)
    assert source.is_symlink() == bool(link_target) and (source.is_symlink() or source.exists()), source
    if link_target:
        assert source.readlink() == link_target, source
    elif source_bytes is not None:
        assert source.read_bytes() == source_bytes, source
    if arguments[0] == 'move':
        assert not Path(arguments[2]).exists(), arguments[2]
    return action


def assert_completed(commands, *arguments):
    """Run the request and return its completed action after checking that the source is gone and no
    review rule was recorded."""
    source = Path(arguments[1])
    action = commands.run(*arguments)
    assert action['status'] == 1 and 'reviewRule' not in action, action
    assert not source.exists() and not source.is_symlink(), source
    return action


def name_and_path_patterns(commands):
    """Check which files require review for a filename pattern, a pattern relative to the filesystem
    root, and a pattern relative to home."""
    # Kind: permanent.
    commands.configure(['*.pem'])
    assert_pending(commands, '*.pem', 'delete', str(place(commands, 'kinds/keys/a.pem')), 'Remove key')
    assert_completed(commands, 'delete', str(place(commands, 'kinds/keys/a.pem.bak')), 'Remove backup')
    rooted_pattern = str(commands.directory / 'kinds' / 'build' / 'output').lstrip('/') + '/'
    commands.configure([rooted_pattern])
    destination = commands.directory / 'kinds' / 'moved-output-file'
    assert_pending(commands, rooted_pattern, 'move', str(place(commands, 'kinds/build/output/f')), str(destination), 'Relocate output')
    assert_completed(commands, 'delete', str(place(commands, 'kinds/elsewhere/build/output/f')), 'Remove output')
    commands.configure(['~/kinds/*.txt'])
    assert_pending(commands, '~/kinds/*.txt', 'delete', str(place(commands, 'kinds/a.txt')), 'Remove text')
    assert_completed(commands, 'delete', str(place(commands, 'kinds/notes/a.txt')), 'Remove nested text')
    print('PASS: name patterns, root patterns, and home patterns apply where their kind says')


def folder_contents_protected(commands):
    """Check that a folder pattern protects nested files and permits deletes in a similarly named
    sibling."""
    # Kind: permanent.
    commands.configure(['~/vault/'])
    assert_pending(commands, '~/vault/', 'delete', str(place(commands, 'vault/deep/file')), 'Remove vault file')
    assert_completed(commands, 'delete', str(place(commands, 'vault-other/deep/file')), 'Remove other file')
    print('PASS: a matched folder protects the items inside it at any depth')


def bracket_folder_name(commands):
    """Check that an escaped bracket and a directory link both protect files under the intended
    directory name."""
    # Kind: permanent.
    album_link = commands.directory / 'photos' / 'alias'
    album_link.parent.mkdir()
    album_link.symlink_to(commands.directory / 'photos' / 'Album[1]', target_is_directory=True)
    for pattern in ('~/photos/Album\\[1\\]/private/**', '~/photos/alias/private/**'):
        commands.configure([pattern])
        assert_pending(commands, pattern, 'delete', str(place(commands, 'photos/Album[1]/private/f')), 'Remove photo')
        assert_completed(commands, 'delete', str(place(commands, 'photos/Album1/private/f')), 'Remove other photo')
    print('PASS: a folder with a bracket in its name is protected under exactly that name')


def linked_patterns(commands):
    """Check how literal and wildcard patterns protect symbolic links, their targets, and links to
    directories."""
    # Kind: permanent.
    documents_folder = commands.directory / 'My Documents'
    linked_document = place(commands, 'My Documents/reports/x')
    documents_link = commands.directory / 'MyDocuments'
    documents_link.symlink_to(documents_folder, target_is_directory=True)
    commands.configure(['~/MyDocuments/'])
    assert_pending(commands, '~/MyDocuments/', 'delete', str(linked_document), 'Remove linked document')
    assert_pending(commands, '~/MyDocuments/', 'delete', str(documents_link), 'Remove the link')
    assert_completed(commands, 'delete', str(place(commands, 'Other Documents/reports/x')), 'Remove other document')
    commands.configure(['~/MyDocument?/'])
    assert_pending(commands, '~/MyDocument?/', 'delete', str(documents_link), 'Remove the link')
    assert_completed(commands, 'delete', str(linked_document), 'Remove linked document')
    commands.configure(['.git/'])
    place(commands, 'link-targets/repository/config')
    folder_link = commands.directory / 'work' / '.git'
    folder_link.parent.mkdir()
    folder_link.symlink_to(commands.directory / 'link-targets' / 'repository', target_is_directory=True)
    assert_pending(commands, '.git/', 'delete', str(folder_link), 'Remove repository link')
    file_link = commands.directory / 'plain' / '.git'
    file_link.parent.mkdir()
    file_link.symlink_to(place(commands, 'link-targets/file'))
    assert_completed(commands, 'delete', str(file_link), 'Remove file link')
    assert (commands.directory / 'link-targets' / 'file').read_bytes() == commands.document.read_bytes()
    print('PASS: a pattern through a link protects the link, its target, and links to folders')


def letter_case(commands):
    """Measure case sensitivity in the test directory and check that the review rule matches path
    spellings accordingly."""
    # Kind: permanent.
    probe_folder = commands.directory / 'spellings'
    probe_folder.mkdir()
    for probe_name in ('probe', 'PROBE'):
        (probe_folder / probe_name).write_text(probe_name)
    ignores_case = len(list(probe_folder.iterdir())) == 1
    commands.configure(['~/Notes/'])
    exact_note = place(commands, 'Notes/exact.txt')
    assert_pending(commands, '~/Notes/', 'delete', str(exact_note), 'Remove note')
    respelled_note = commands.directory / 'notes' / 'respelled.txt'
    if ignores_case:
        place(commands, 'Notes/respelled.txt')
        assert_pending(commands, '~/Notes/', 'delete', str(respelled_note), 'Remove respelled note')
    else:
        assert_completed(commands, 'delete', str(place(commands, 'notes/respelled.txt')), 'Remove respelled note')
    assert_completed(commands, 'delete', str(place(commands, 'Nodes/other.txt')), 'Remove other note')
    print('PASS: letter case follows the folder that holds the name (ignores case: ' + str(ignores_case) + ')')


def recorded_pattern(commands):
    """Check that a pending delete records the first applicable pattern in configuration order."""
    # Kind: permanent.
    for patterns, first_protecting_pattern in ((['*.pem', '~/order/vault/'], '*.pem'), (['~/order/vault/', '*.pem'], '~/order/vault/')):
        commands.configure(patterns)
        assert_pending(commands, first_protecting_pattern, 'delete', str(place(commands, 'order/vault/key.pem')), 'Remove key')
    commands.configure(['*.txt', 'notes*'])
    assert_pending(commands, '*.txt', 'delete', str(place(commands, 'order/notes.txt')), 'Remove notes')
    assert_completed(commands, 'delete', str(place(commands, 'order/draft.md')), 'Remove draft')
    print('PASS: list order decides which protecting pattern is recorded')


def folder_requests(commands):
    """Check that a delete or move of a directory waits for review when a descendant matches, and
    records the first matching pattern."""
    # Kind: permanent.
    commands.configure(['.git/'])
    project_folder = commands.directory / 'contents' / 'proj'
    repository_file = place(commands, 'contents/proj/.git/config')
    assert_pending(commands, '.git/', 'delete', str(project_folder), 'Remove project')
    archive_folder = commands.directory / 'contents' / 'archive'
    archive_folder.mkdir()
    assert_pending(commands, '.git/', 'move', str(project_folder), str(archive_folder / 'proj'), 'Archive project')
    commands.configure(['*.pem', '.git/'])
    key_file = place(commands, 'contents/proj/deep/key.pem')
    assert_pending(commands, '*.pem', 'delete', str(project_folder), 'Remove project')
    for kept_file in (repository_file, key_file):
        assert kept_file.read_bytes() == commands.document.read_bytes(), kept_file
    place(commands, 'contents/plain/readme')
    assert_completed(commands, 'delete', str(commands.directory / 'contents' / 'plain'), 'Remove plain folder')
    print('PASS: a folder request waits when the folder contains a protected item')


def unfollowed_link(commands):
    """Delete a directory containing a symbolic link and check that the link is in trash and its
    target is intact."""
    # Kind: permanent.
    commands.configure(['.git/'])
    repository_file = place(commands, 'links/proj/.git/config')
    linker_folder = commands.directory / 'links' / 'linker'
    linker_folder.mkdir()
    (linker_folder / 'ref').symlink_to(commands.directory / 'links' / 'proj', target_is_directory=True)
    delete_action = assert_completed(commands, 'delete', str(linker_folder), 'Remove linker')
    assert (commands.directory / 'trash' / delete_action['trashID'] / 'ref').is_symlink()
    assert repository_file.read_bytes() == commands.document.read_bytes()
    print('PASS: a link inside a deleted folder is not followed')


def unlock_folders(directory):
    """Set owner permissions to read, write, and search on descendant directories that lack all three,
    skipping symbolic links."""
    for parent, folder_names, _ in os.walk(directory):
        for folder_name in folder_names:
            folder = Path(parent) / folder_name
            if not folder.is_symlink() and folder.stat().st_mode & 0o700 == 0:
                folder.chmod(0o700)


def unreadable_folders(commands):
    """Check when an unreadable directory causes a pending delete or a warning in text and JSON.
    Restore access to the test directories afterward."""
    # Kind: permanent.
    try:
        for patterns, case_name in (([], 'none'), ([''], 'empty'), (['~/Contracts/'], 'elsewhere')):
            commands.configure(patterns)
            source = commands.directory / 'unreadable' / case_name / 'old'
            place(commands, f'unreadable/{case_name}/old/a.txt')
            (source / 'locked').mkdir()
            (source / 'locked').chmod(0)
            delete_action = assert_completed(commands, 'delete', str(source), 'Remove old downloads')
            assert (commands.directory / 'trash' / delete_action['trashID'] / 'a.txt').read_bytes() == commands.document.read_bytes()
        commands.configure(['*.pem'])
        for case_name, key_is_visible, json_requested in (('visible', True, False), ('hidden', False, False),
                                                      ('visible-json', True, True), ('hidden-json', False, True)):
            source = commands.directory / 'unreadable' / case_name / 'old'
            place(commands, f'unreadable/{case_name}/old/a.txt')
            if key_is_visible:
                place(commands, f'unreadable/{case_name}/old/a.pem')
            locked_folder = source / 'locked'
            locked_folder.mkdir()
            locked_folder.chmod(0)
            warning = commands.catalog['warning']['unreadable'].replace('%q', json.dumps(str(locked_folder)))
            if json_requested:
                delete_output = json.loads(commands.invoke('delete', str(source), 'Remove old downloads', exit_code=1).stdout)
                assert [action['source'] for action in delete_output['actions']] == [str(source)], delete_output
                assert delete_output.get('problems') == (None if key_is_visible else [warning]), delete_output
            else:
                command_process = plain_output(commands, 'delete', str(source), 'Remove old downloads')
                assert command_process.returncode == 1 and (warning in command_process.stdout.splitlines()) != key_is_visible, command_process
            pending_actions = commands.run('list', '--status', 'pending')
            assert pending_actions and pending_actions[-1]['source'] == str(source), pending_actions
            pending_action = pending_actions[-1]
            assert pending_action['reviewRule'] == '*.pem', pending_action
            assert (source / 'a.txt').read_bytes() == commands.document.read_bytes()
            assert locked_folder.is_dir() and locked_folder.stat().st_mode & 0o777 == 0
            approved_action = commands.run('dispose', str(pending_action['id']), 'approve')
            assert approved_action['status'] == 1 and not source.exists(), approved_action
            assert (commands.directory / 'trash' / approved_action['trashID'] / 'a.txt').read_bytes() == commands.document.read_bytes()
    finally:
        unlock_folders(commands.directory)
    print('PASS: an unreadable folder holds a request only where a pattern could apply inside it')


def occupant_contents(commands):
    """Check whether a move or restore can replace a directory when a review rule protects a file
    inside it."""
    # Kind: permanent.
    commands.configure(['*.pem'])
    unprotected_moving_folder = place(commands, 'occupied/plain-moving/document').parent
    unprotected_occupant_folder = place(commands, 'occupied/plain-occupant/notes/a.txt').parents[1]
    replacement_result = commands.run('move', '--force', str(unprotected_moving_folder),
                                      str(unprotected_occupant_folder), 'Replace folder')
    move_action, delete_action = replacement_result['actions']
    assert move_action['status'] == delete_action['status'] == 1 and 'reviewRule' not in delete_action, replacement_result
    assert not unprotected_moving_folder.exists()
    assert (unprotected_occupant_folder / 'document').read_bytes() == commands.document.read_bytes()
    assert (commands.directory / 'trash' / delete_action['trashID'] / 'notes' / 'a.txt').read_bytes() == commands.document.read_bytes()
    moving_folder = place(commands, 'occupied/moving/document').parent
    occupant_folder = place(commands, 'occupied/occupant/keys/a.pem').parents[1]
    replacement_result = commands.run('move', '--force', str(moving_folder), str(occupant_folder), 'Replace folder', exit_code=1)
    move_action, delete_action = replacement_result['actions']
    assert move_action['status'] == 2 and 'reviewRule' not in move_action and move_action['blockerID'] == delete_action['id'], replacement_result
    assert delete_action['status'] == 2 and delete_action['reviewRule'] == '*.pem', replacement_result
    assert (moving_folder / 'document').read_bytes() == (occupant_folder / 'keys' / 'a.pem').read_bytes() == commands.document.read_bytes()
    commands.configure([])
    unprotected_original_folder = place(commands, 'occupied/plain-original/document').parent
    unprotected_original_action = commands.run('delete', str(unprotected_original_folder), 'Retain original folder')
    place(commands, 'occupied/plain-original/notes/a.txt')
    original_path = place(commands, 'occupied/original/document').parent
    original_action = commands.run('delete', str(original_path), 'Retain original folder')
    place(commands, 'occupied/original/keys/a.pem')
    commands.configure(['*.pem'])
    restoration_result = commands.run('restore', '--force', str(unprotected_original_action['id']))
    occupant_delete, restored_action = restoration_result['actions']
    assert occupant_delete['type'] == 'delete' and occupant_delete['status'] == 1 and 'reviewRule' not in occupant_delete, restoration_result
    assert restored_action['id'] == unprotected_original_action['id'] and restored_action['status'] == 4, restoration_result
    assert (unprotected_original_folder / 'document').read_bytes() == commands.document.read_bytes()
    assert not (unprotected_original_folder / 'notes').exists()
    assert (commands.directory / 'trash' / occupant_delete['trashID'] / 'notes' / 'a.txt').read_bytes() == commands.document.read_bytes()
    command_process = commands.invoke('restore', '--force', str(original_action['id']), exit_code=1)
    pending_delete = commands.printed_json(command_process)
    assert pending_delete['type'] == 'delete' and pending_delete['status'] == 2 and pending_delete['reviewRule'] == '*.pem'
    assert json.loads(command_process.stderr)['error'] == restore_pending_text(commands, pending_delete), command_process.stderr
    assert (original_path / 'keys' / 'a.pem').read_bytes() == commands.document.read_bytes()
    assert commands.run('view', str(original_action['id'])) == original_action
    print('PASS: replacement checks the contents of the occupant it would delete')


def malformed_pattern(commands):
    """Check that a malformed rule holds deletes for review and appears in the diagnostics for both
    delete and config."""
    # Kind: permanent.
    error_text = (commands.catalog['error']['ruleMalformedDetail']
                  .replace('%q', json.dumps('[abc')).replace('%w', commands.catalog['error']['ruleMalformed']))
    commands.configure(['[abc'])
    notes_file = place(commands, 'malformed/notes.txt')
    command_process = commands.invoke('delete', str(notes_file), 'Remove notes', exit_code=1)
    assert command_process.stdout and json.loads(command_process.stderr) == {'error': error_text}, command_process
    pending_action = commands.printed_json(command_process)
    assert pending_action['status'] == 2 and pending_action['reviewRule'] == '[abc', pending_action
    assert commands.run('view', str(pending_action['id'])) == pending_action
    text_delete = plain_output(commands, 'delete', str(notes_file), 'Remove notes')
    assert text_delete.returncode == 1 and text_delete.stderr.splitlines() == [error_text], text_delete
    assert len([action for action in commands.run('list', '--status', 'pending') if action['source'] == str(notes_file)]) == 2
    assert notes_file.read_bytes() == commands.document.read_bytes()
    commands.configure(['*.pem', '[abc'])
    command_process = commands.invoke('delete', str(place(commands, 'malformed/a.pem')), 'Remove key', exit_code=1)
    assert commands.printed_json(command_process)['reviewRule'] == '*.pem' and json.loads(command_process.stderr) == {'error': error_text}, command_process
    config_display = plain_output(commands, 'config')
    review_line = commands.catalog['config']['review'].split() + ['*.pem,', '[abc']
    assert config_display.returncode == 1 and config_display.stderr.splitlines() == [error_text], config_display
    assert review_line in [line.split() for line in config_display.stdout.splitlines()], config_display.stdout
    command_process = commands.invoke('config', exit_code=1)
    assert json.loads(command_process.stdout)['requireReview'] == ['*.pem', '[abc'], command_process
    assert json.loads(command_process.stderr) == {'error': error_text}, command_process
    commands.configure(['*.pem'])
    config_display = plain_output(commands, 'config')
    assert config_display.returncode == 0 and not config_display.stderr and config_display.stdout, config_display
    assert_completed(commands, 'delete', str(notes_file), 'Remove notes')
    print('PASS: a malformed pattern holds every delete and is reported by requests and by config')


def action_lists(commands):
    """Check that JSON operation results wrap even a single action in a list, while view returns a
    record and list returns an array."""
    # Kind: permanent.
    def listed_action(*arguments, exit_code=0):
        """Run the command and return its sole action after checking that the JSON response contains
        only the actions list."""
        printed_result = json.loads(commands.invoke(*arguments, exit_code=exit_code).stdout)
        assert list(printed_result) == ['actions'] and len(printed_result['actions']) == 1, (arguments, printed_result)
        return printed_result['actions'][0]

    commands.configure([])
    source = commands.directory / 'shapes' / 'document'
    destination = commands.directory / 'shapes' / 'moved-document'
    delete_action = listed_action('delete', str(place(commands, 'shapes/document')), 'Remove document')
    assert delete_action['type'] == 'delete' and delete_action['status'] == 1 and not source.exists(), delete_action
    restored_action = listed_action('restore', str(delete_action['id']))
    assert restored_action['id'] == delete_action['id'] and restored_action['status'] == 4 and source.exists(), restored_action
    move_action = listed_action('move', str(source), str(destination), 'Relocate document')
    assert move_action['type'] == 'move' and move_action['status'] == 1 and destination.exists(), move_action
    commands.configure([str(destination)])
    pending_action = listed_action('delete', str(destination), 'Remove relocated document', exit_code=1)
    assert pending_action['status'] == 2 and destination.exists(), pending_action
    denied_action = listed_action('dispose', str(pending_action['id']), 'deny')
    assert denied_action['id'] == pending_action['id'] and denied_action['status'] == 3 and destination.exists(), denied_action
    assert json.loads(commands.invoke('view', str(denied_action['id'])).stdout) == denied_action
    denied_actions = json.loads(commands.invoke('list', '--status', 'denied').stdout)
    assert isinstance(denied_actions, list) and denied_action in denied_actions, denied_actions
    print('PASS: delete, move, dispose, and restore print their actions in a list, also for one action')


def assert_notifications(listener, action_ids):
    """Accept one connection per expected action ID and check the token and delivery order. Set a
    short timeout on the supplied listener to check for unexpected notifications."""
    for action_id in action_ids:
        listener.settimeout(1)
        connection, _ = listener.accept()
        with connection:
            message = json.load(connection.makefile())
        assert message == {'id': action_id, 'token': 'test-token'}, message
    listener.settimeout(0.05)
    try:
        connection, _ = listener.accept()
    except TimeoutError:
        return
    with connection:
        raise AssertionError('Unexpected pending notification: ' + str(json.load(connection.makefile())))


def new_home(shared_commands, name):
    """Return commands that use their own new home directory under the shared test directory."""
    return Commands(shared_commands.binary, shared_commands.directory / name, shared_commands.document)


def text_output(commands, *arguments, answer='', exit_code=0):
    """Run the binary without --json, check its exit status, and return the completed process."""
    process = subprocess.run([commands.binary, *arguments], env=commands.environment, input=answer,
                             capture_output=True, text=True, timeout=10)
    assert process.returncode == exit_code, (arguments, process.returncode, process.stdout, process.stderr)
    return process


def write_settings(commands, review, extra_settings=''):
    """Write a configuration with the test trash directory, the review patterns, and further settings."""
    settings_directory = commands.directory / '.saferm'
    settings_directory.mkdir(exist_ok=True)
    (settings_directory / 'config.toml').write_text(
        'trash-path = ' + json.dumps(str(commands.directory / 'trash')) + '\n' + extra_settings
        + 'require-review = ' + json.dumps([str(pattern) for pattern in review]) + '\n')


def read_question(process, expects_json, seconds=10):
    """Return the text or JSON question from standard error and the queue of subsequent characters.

    If standard error closes or the allotted time expires before a complete question
    arrives, kill the process and raise AssertionError.
    """
    error_characters = queue.Queue()

    def collect_characters():
        """Read standard error into the shared queue one character at a time, ending with an empty
        string at EOF."""
        while True:
            error_character = process.stderr.read(1)
            error_characters.put(error_character)
            if error_character == '':
                return

    threading.Thread(target=collect_characters, daemon=True).start()
    question, deadline = '', time.monotonic() + seconds
    while True:
        try:
            error_character = error_characters.get(timeout=max(0.0, deadline - time.monotonic()))
        except queue.Empty:
            error_character = ''
        if error_character == '':
            process.kill()
            raise AssertionError('no complete question on standard error: ' + repr(question))
        question += error_character
        if not expects_json and error_character == '\n':
            return question, error_characters
        if expects_json and error_character == '}':
            try:
                json.loads(question)
            except json.JSONDecodeError:
                continue
            return question, error_characters


def read_remainder(error_characters, seconds=10):
    """Return the text that the queue of read_question receives until standard error closes."""
    remainder = ''
    while True:
        error_character = error_characters.get(timeout=seconds)
        if error_character == '':
            return remainder
        remainder += error_character


def occupant_bytes():
    """Return the repository license bytes for use as the occupant of a test path."""
    return (Path(__file__).resolve().parents[1] / 'LICENSE').read_bytes()


def root_command_line(shared_commands):
    """Check the root help forms, unknown-command diagnostic, and rejection of command-specific flags
    at the root."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'root-command-line')
    commands.configure([])
    for _ in range(2):
        shown, help_page = text_output(commands), text_output(commands, 'help')
        assert (shown.stdout, shown.stderr) == (help_page.stdout, '') and shown.stdout, (shown, help_page)
        source = commands.source('recorded document')
        commands.run('delete', str(source), 'Remove document')
    assert source.name in text_output(commands, 'list').stdout
    help_pages = [text_output(commands, *help_form).stdout for help_form in (['help'], ['--help'], ['-h'])]
    assert help_pages[0] == help_pages[1] == help_pages[2], help_pages
    assert all(name in help_pages[0] for name in ('delete', 'move', 'list', 'view', 'dispose', 'restore', 'purge', 'cleanup', 'config'))
    unknown = text_output(commands, 'show', exit_code=1)
    assert unknown.stdout == '' and unknown.stderr == '"show": ' + commands.catalog['error']['commandUnknown'] + '\n', unknown
    for root_flags in (['-j'], ['--json'], ['--limit', '3']):
        rejected = text_output(commands, *root_flags, exit_code=1)
        assert rejected.stdout == '' and rejected.stderr, rejected
    print('PASS: no command and the help forms show one page, an unknown command is named, and root flags are rejected')


def version_forms(shared_commands):
    """Check that the version command and flags write saferm and the executable's module version on
    one line with malformed configuration text and no history database, and that the JSON form holds
    that version alone."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'version-forms')
    build_information = subprocess.run(['go', 'version', '-m', commands.binary], stdout=subprocess.PIPE, text=True, check=True).stdout
    module_fields = next(line.split() for line in build_information.splitlines() if line.split()[:1] == ['mod'])
    stamped_version = module_fields[2].removeprefix('v')
    assert stamped_version, build_information
    settings = commands.directory / '.saferm' / 'config.toml'
    settings.parent.mkdir()
    settings.write_text('invalid = [')
    for version_form in (['version'], ['--version'], ['-v']):
        shown = text_output(commands, *version_form)
        assert shown.stdout == 'saferm ' + stamped_version + '\n' and shown.stderr == '', (version_form, shown)
    assert json.loads(text_output(commands, 'version', '--json').stdout) == {'version': stamped_version}
    for version_switch in ('--version', '-v'):
        refused = text_output(commands, version_switch, 'config', '--setup', '--reset', answer='y\n', exit_code=1)
        assert refused.stdout == '' and commands.catalog['error']['inputInvalid'] in refused.stderr, refused
        assert text_output(commands, version_switch, 'config', '--help').stdout == text_output(commands, 'help', 'config').stdout != ''
    assert sorted(path.name for path in settings.parent.iterdir()) == ['config.toml'] and settings.read_text() == 'invalid = ['
    print('PASS: version, --version, and -v print saferm and the stamped version (' + stamped_version + ') without settings or history')


# Catalog keys for the columns in a text history list, in display order.
LIST_COLUMNS = ('id', 'date', 'type', 'status', 'requester', 'reason', 'paths')


def read_rows(commands, list_lines):
    """Return one dictionary per displayed action, using the catalog headings to locate each column
    and stripping trailing padding."""
    column_starts, search_start = [], 0
    for column in LIST_COLUMNS:
        heading = commands.catalog['listHeading'][column]
        assert heading in list_lines[0][search_start:], (heading, list_lines)
        column_starts.append(list_lines[0].index(heading, search_start))
        search_start = column_starts[-1] + len(heading)
    column_ends = column_starts[1:] + [None]
    return [{column: list_line[start:end].rstrip(' ') for column, start, end in zip(LIST_COLUMNS, column_starts, column_ends)}
            for list_line in list_lines[1:]]


def list_rows(shared_commands):
    """Check how the text list orders and limits action records, shortens long fields, and displays
    the same rows in a pipe and on a terminal."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'list-rows')
    held_document, held_folder = commands.directory / 'held document.txt', commands.directory / 'held folder'
    commands.configure([str(held_document), str(held_folder)])
    first_delete = commands.run('delete', str(commands.source('first document.txt')), 'Remove the first document')
    odd_delete = commands.run('delete', str(commands.source('odd\tname\nwith breaks.txt')), 'Remove the oddly named document')
    pending_delete = commands.run('delete', str(commands.source(held_document.name)), 'Remove the held document', exit_code=1)
    moving = place(commands, 'client engagements/2026 quarterly reviews/supporting material/charts and tables/'
                             'final versions/summary chart.png')
    long_reason = ('Archive the chart because the quarterly review closed and the folder is being cleared this week '
                   'before the next engagement starts')
    completed_move = commands.run('move', '--requester', 'Agent One', str(moving), str(moving.with_name('archived chart.png')),
                                  long_reason)
    pending_move = commands.run('move', str(place(commands, 'held folder/moving document.txt')),
                                str(commands.directory / 'moved document.txt'), 'Relocate the held document', exit_code=1)
    later_deletes = [commands.run('delete', str(commands.source(f'later document {index}.txt')), 'Remove a later document')
                     for index in range(3)]
    recorded_actions = (first_delete, odd_delete, pending_delete, completed_move, pending_move, *later_deletes)
    assert [action['status'] for action in recorded_actions] == [1, 1, 2, 1, 2, 1, 1, 1], recorded_actions

    labels, ellipsis = commands.catalog['list'], commands.catalog['list']['ellipsis']
    arrow = ' ' + labels['to'] + ' '

    def listed(shown_actions, match_count, *arguments):
        """Check the displayed action IDs, their order, and the count of omitted matches. Return the
        displayed cells keyed by column name."""
        list_lines = text_output(commands, 'list', *arguments).stdout.splitlines()
        count_lines = [labels['omitted'] % (len(shown_actions), match_count)] if len(shown_actions) < match_count else []
        assert list_lines[1 + len(shown_actions):] == count_lines, (arguments, list_lines)
        shown_rows = read_rows(commands, list_lines[:1 + len(shown_actions)])
        assert [row_cells['id'] for row_cells in shown_rows] == [str(action['id']) for action in shown_actions], (arguments, list_lines)
        return shown_rows

    every_action = [pending_delete, pending_move, first_delete, odd_delete, completed_move, *later_deletes]
    shown_rows = listed(every_action, 8)
    for row_cells, action in zip(shown_rows, every_action):
        created = datetime.strptime(action['createdAt'][:19], '%Y-%m-%dT%H:%M:%S').replace(tzinfo=timezone.utc)
        assert row_cells['date'] == created.astimezone().strftime('%d %b %Y %H:%M'), row_cells
        assert row_cells['type'] == commands.catalog['listType'][action['type']], row_cells
        assert row_cells['status'] == commands.catalog['status'][str(action['status'])], row_cells
        assert row_cells['requester'] == action.get('requester', commands.catalog['display']['unset']), row_cells
        assert len(row_cells['paths']) <= 80 and len(row_cells['reason']) <= 40, row_cells

    assert shown_rows[3]['paths'].endswith('/odd\\tname\\nwith breaks.txt'), shown_rows[3]
    move_cells = shown_rows[4]
    whole_paths = completed_move['source'] + arrow + completed_move['destination']
    shown_source, _, shown_destination = move_cells['paths'].partition(arrow)
    assert arrow in move_cells['paths'] and len(whole_paths) > 80 and move_cells['paths'] != whole_paths, move_cells
    for shown_path, path in ((shown_source, completed_move['source']), (shown_destination, completed_move['destination'])):
        kept_start, _, kept_end = shown_path.partition(ellipsis)
        assert path.startswith(kept_start) and path.endswith(kept_end) and kept_end.endswith(Path(path).name), move_cells
    assert move_cells['reason'].endswith(ellipsis) and long_reason.startswith(move_cells['reason'].removesuffix(ellipsis)), move_cells
    assert len(move_cells['reason']) == 40, move_cells
    assert shown_rows[0]['paths'].endswith('/held document.txt') and shown_rows[0]['reason'] == 'Remove the held document', shown_rows[0]
    assert shown_rows[1]['paths'].endswith('moved document.txt') and arrow in shown_rows[1]['paths'], shown_rows[1]

    listed(every_action, 8, '--limit', '0')
    listed([pending_delete, pending_move, *later_deletes[1:]], 8, '--limit', '4')
    listed([pending_delete, pending_move, later_deletes[2]], 8, '--limit', '3')
    listed([pending_delete, pending_move], 8, '--limit', '2')
    listed([pending_move], 8, '--limit', '1')
    listed(later_deletes[1:], 6, '--status', 'completed', '--limit', '2')
    listed([pending_move], 2, '--status', 'pending', '--limit', '1')
    assert terminal_output(commands, 'list').splitlines() == text_output(commands, 'list').stdout.splitlines()
    print('PASS: the text list shows one line for each action, pending actions first and then the most recent')


def list_limits(shared_commands):
    """Check limits, filters, match counts, invalid arguments, and JSON ordering. Verify that cleanup
    also reaches orphaned moves outside the configured list limit."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'list-limits')
    commands.configure([])
    delete_ids, delete_sources, move_ids, move_destinations = [], {}, [], []
    for index in range(47):
        source = commands.source(f'deleted-{index:02}.txt')
        delete_ids.append(commands.run('delete', str(source), 'Remove document')['id'])
        delete_sources[delete_ids[-1]] = source
        move_destinations.append(commands.directory / f'moved-{index:02}.txt')
        move_ids.append(commands.run('move', str(commands.source(f'moving-{index:02}.txt')), str(move_destinations[-1]), 'Relocate document')['id'])
    assert max(move_ids) > max(delete_ids)
    newest_first = delete_ids[::-1]

    def assert_shown(list_process, shown_ids, match_count):
        """Check that the text lists exactly the expected deletes and reports the number of matches
        when the limit omits some."""
        listed_ids = {delete_id for delete_id, source in delete_sources.items() if source.name in list_process.stdout}
        assert listed_ids == set(shown_ids), (listed_ids, shown_ids, list_process.stdout)
        omitted_text = commands.catalog['list']['omitted'] % (len(shown_ids), match_count)
        if len(shown_ids) < match_count:
            assert list_process.stdout.rstrip('\n').endswith('\n' + omitted_text), list_process.stdout
        else:
            assert commands.catalog['list']['omitted'].split('%d')[0] not in list_process.stdout, list_process.stdout

    assert_shown(text_output(commands, 'list', '--type', 'delete'), newest_first[:20], 47)
    assert commands.catalog['list']['omitted'] % (20, 94) in text_output(commands, 'list').stdout
    assert_shown(text_output(commands, 'list', '--type', 'delete', '--limit', '5'), newest_first[:5], 47)
    assert_shown(text_output(commands, 'list', '--limit', '0', '--type', 'delete'), newest_first, 47)
    write_settings(commands, [], 'list-limit = 3\n')
    assert_shown(text_output(commands, 'list', '--type', 'delete'), newest_first[:3], 47)
    assert_shown(text_output(commands, 'list', '--type', 'delete', '--limit', '5'), newest_first[:5], 47)
    restored_ids = [commands.run('restore', str(delete_id))['id'] for delete_id in delete_ids[:5]]
    for delete_id in restored_ids:
        delete_sources[delete_id] = Path(commands.run('view', str(delete_id))['source'])
    exact = text_output(commands, 'list', '--status', 'restored', '--type', 'delete', '--limit', '5')
    assert_shown(exact, restored_ids[::-1], 5)
    assert [action['id'] for action in commands.run('list', '--type', 'delete')] == delete_ids
    assert [action['id'] for action in commands.run('list', '--type', 'delete', '--limit', '0')] == delete_ids
    assert [action['id'] for action in commands.run('list', '--type', 'delete', '--limit', '5')] == newest_first[:5]
    assert commands.run('list', '--status', 'denied') == []
    assert text_output(commands, 'list', '--status', 'denied').stdout
    assert [action['id'] for action in commands.run('list', '--type', 'delete', '--limit', '010')] == newest_first[:10]
    for limit_arguments in (['--limit', 'many'], ['--limit', '-1'], ['--limit=-1'], ['--limit', '1.5'], ['--limit', '0x10'],
                            ['--limit', '99999999999999999999'], ['--limit', ''], ['--limit']):
        refused = text_output(commands, 'list', *limit_arguments, exit_code=1)
        assert refused.stdout == '' and refused.stderr, refused
        refused = commands.invoke('list', *limit_arguments, exit_code=1)
        assert refused.stdout == '' and json.loads(refused.stderr)['error'], refused
    for json_flag in ('--json', '-j'):
        refused = text_output(commands, 'list', '--limit', 'many', json_flag, exit_code=1)
        assert refused.stdout == '' and refused.stderr.strip() and not refused.stderr.lstrip().startswith('{'), refused
        refused = text_output(commands, 'list', '--limit', '-1', json_flag, exit_code=1)
        assert refused.stdout == '' and json.loads(refused.stderr)['error'], refused
    for destination in move_destinations[:5]:
        destination.rename(destination.with_suffix('.kept'))
    removed = commands.run('cleanup', '--orphans')['removed']
    assert set(move_ids[:5]) <= set(removed) and len(removed) > 3, removed
    print('PASS: list counts every match, shows the newest up to its limit, and cleanup reaches past that limit')


def preference_settings(shared_commands):
    """Check the defaults, saved values, and invalid-value diagnostics for the list limit and CLI
    notification preference."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'preferences')
    default_document = tomllib.loads(text_output(commands, 'config', '--default').stdout)
    assert default_document['list-limit'] == 20 and default_document['cli-no-notify'] is False, default_document
    default_settings = commands.run('config', '--default')
    assert default_settings['listLimit'] == 20 and default_settings['cliNoNotify'] is False, default_settings
    text_output(commands, 'config', '--setup')
    settings = commands.directory / '.saferm' / 'config.toml'
    installed = tomllib.loads(settings.read_text())
    assert installed['list-limit'] == 20 and installed['cli-no-notify'] is False, installed
    earlier_document = ('trash-path = ' + json.dumps(str(commands.directory / 'trash'))
                        + '\nretain-period = 30\nrequire-review = []\n')
    settings.write_text(earlier_document)
    configuration = commands.run('config')
    assert configuration['listLimit'] == 20 and configuration['cliNoNotify'] is False, configuration
    assert 'invalidListLimit' not in configuration and 'invalidCliNoNotify' not in configuration, configuration
    assert settings.read_text() == earlier_document
    for index in range(7):
        commands.run('delete', str(commands.source(f'listed-{index}.txt')), 'Remove document')

    def listed_count():
        """Return how many of the seven deleted files the text list names, and the text."""
        listed = text_output(commands, 'list').stdout
        return sum(f'listed-{index}.txt' in listed for index in range(7)), listed

    assert listed_count()[0] == 7
    settings.write_text(earlier_document + 'list-limit = 5\ncli-no-notify = true\n')
    shown_count, limited = listed_count()
    assert shown_count == 5 and limited.rstrip('\n').endswith('\n' + commands.catalog['list']['omitted'] % (5, 7)), limited
    configuration = commands.run('config')
    assert configuration['listLimit'] == 5 and configuration['cliNoNotify'] is True, configuration
    settings.write_text(earlier_document + 'list-limit = 0\n')
    assert listed_count()[0] == 7
    settings.write_text(earlier_document + 'list-limit = -2\ncli-no-notify = true\n')
    configuration = commands.run('config')
    assert configuration['listLimit'] == 20 and configuration['invalidListLimit'] == '-2', configuration
    assert configuration['cliNoNotify'] is True and 'invalidCliNoNotify' not in configuration, configuration
    assert_invalid_value_shown(commands, '-2')
    assert listed_count()[0] == 7
    settings.write_text(earlier_document + 'list-limit = ""\ncli-no-notify = ""\n')
    configuration = commands.run('config')
    assert configuration['listLimit'] == 20 and configuration['cliNoNotify'] is False, configuration
    assert configuration['invalidListLimit'] == configuration['invalidCliNoNotify'] == '""', configuration
    assert_invalid_value_shown(commands, '""')
    print('PASS: list-limit and cli-no-notify default, load from earlier files, apply, and report unusable values')


def directory_moves(shared_commands):
    """Check that moving a file into a directory records its full destination and uses that path for
    replacement, approval, and restore."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'directory-moves')
    commands.configure([])
    folder = commands.directory / 'shulem'
    deep_file = place(commands, 'shulem/deep/zzz.txt')
    document = commands.source('doc.txt')
    neighbor = place(commands, 'shulem/neighbor.txt')
    for source, destination, recorded in ((deep_file, str(folder) + os.sep, folder / 'zzz.txt'), (document, str(folder), folder / 'doc.txt')):
        moved = commands.run('move', str(source), destination, 'Collect document')
        assert moved['status'] == 1 and moved['destination'] == str(recorded), moved
        assert recorded.read_bytes() == commands.document.read_bytes() and not source.exists()
        restored = commands.run('restore', str(moved['id']))
        assert restored['status'] == 4 and source.read_bytes() == commands.document.read_bytes() and not recorded.exists()
    occupant = folder / 'doc.txt'
    occupant.write_bytes(occupant_bytes())
    declined = commands.invoke('move', str(document), str(folder), 'Replace one document', answer='n\n', exit_code=1)
    assert json.loads(declined.stderr)['path'] == str(occupant), declined.stderr
    assert occupant.read_bytes() == occupant_bytes() and document.exists()
    moved, deleted = commands.run('move', '--force', str(document), str(folder), 'Replace one document')['actions']
    assert moved['destination'] == deleted['source'] == str(occupant) and moved['status'] == deleted['status'] == 1
    assert occupant.read_bytes() == commands.document.read_bytes()
    assert (commands.directory / 'trash' / deleted['trashID']).read_bytes() == occupant_bytes()
    assert neighbor.read_bytes() == commands.document.read_bytes() and deep_file.exists()
    protected = commands.source('protected.txt')
    commands.configure([str(protected)])
    pending = commands.run('move', str(protected), str(folder), 'Collect protected document', exit_code=1)
    assert pending['status'] == 2 and pending['destination'] == str(folder / 'protected.txt') and protected.exists(), pending
    approved = commands.run('dispose', str(pending['id']), 'approve')
    assert approved['status'] == 1 and (folder / 'protected.txt').read_bytes() == commands.document.read_bytes()
    assert commands.run('restore', str(pending['id']))['status'] == 4 and protected.exists()
    commands.configure([])
    previous_history = commands.run('list')
    for source, destination in ((deep_file, deep_file.parent), (folder, deep_file.parent)):
        refused = text_output(commands, 'move', str(source), str(destination), 'Move onto itself', exit_code=1)
        assert refused.stdout == '' and commands.catalog['error']['fileOverlap'] in refused.stderr, refused
    assert commands.run('list') == previous_history and deep_file.read_bytes() == commands.document.read_bytes()
    print('PASS: a file moved to a directory lands inside it; collisions, approval, and restore use that path')


def same_file_moves(shared_commands):
    """Check that a move between names for the same file fails before asking for consent, including
    alternate case spellings on volumes that support them."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'same-file-moves')
    commands.configure([])
    original = commands.source('Quarterly.txt')
    alias = commands.directory / 'alias.txt'
    os.link(original, alias)
    other_names = [alias]
    respelled = commands.directory / 'quarterly.txt'
    if respelled.exists():
        other_names.append(respelled)
    previous_history = commands.run('list')
    for other_name in other_names:
        for arguments, answer in ((['move', str(original), str(other_name), 'Rename document'], 'y\n'),
                                  (['move', '--force', str(original), str(other_name), 'Rename document'], '')):
            refused = text_output(commands, *arguments, answer=answer, exit_code=1)
            assert refused.stdout == '' and refused.stderr.count('\n') == 1, refused
            assert commands.catalog['error']['fileOverlap'] in refused.stderr, refused
    assert commands.run('list') == previous_history
    assert original.read_bytes() == alias.read_bytes() == commands.document.read_bytes()
    assert 'Quarterly.txt' in os.listdir(commands.directory) and not (commands.directory / 'trash').exists()

    projects = commands.directory / 'Projects'
    kept = projects / 'child' / 'kept document'
    kept.parent.mkdir(parents=True)
    kept.write_bytes(commands.document.read_bytes())
    respelled_projects = commands.directory / 'projects'
    if respelled_projects.exists():
        for arguments, answer in ((['move', str(projects), str(respelled_projects / 'child'), 'Nest folder'], 'y\n'),
                                  (['move', '--force', str(projects), str(respelled_projects / 'child'), 'Nest folder'], '')):
            refused = text_output(commands, *arguments, answer=answer, exit_code=1)
            assert refused.stdout == '' and commands.catalog['error']['fileOverlap'] in refused.stderr, refused
        assert commands.run('list') == previous_history and kept.read_bytes() == commands.document.read_bytes()
        assert 'Projects' in os.listdir(commands.directory) and not (commands.directory / 'trash').exists()
    print('PASS: a move between two names of one file changes nothing (' + str(len(other_names)) + ' other names), and a folder is '
          + ('not moved into its own child under another spelling' if respelled_projects.exists() else 'spelled one way on this volume'))


def replacement_consent(shared_commands):
    """Check that consent and force produce the same linked records, review requirements, and file
    contents for an occupied move."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'replacement-consent')
    commands.configure([])
    source, free_destination = commands.source('free-source'), commands.directory / 'free-destination'
    unasked = text_output(commands, 'move', str(source), str(free_destination), 'Relocate document')
    assert unasked.stderr == '' and free_destination.exists()
    source, destination = commands.source('asked-source'), commands.directory / 'asked-destination'
    destination.write_bytes(occupant_bytes())
    previous_history = commands.run('list')
    for answer in ('n\n', '\n', ''):
        declined = text_output(commands, 'move', str(source), str(destination), 'Replace document', answer=answer, exit_code=1)
        assert declined.stdout.strip() == commands.catalog['notice']['canceled'], declined
        assert declined.stderr.count('\n') == 1 and str(destination) in declined.stderr, declined
        assert declined.stderr.rstrip().endswith(commands.catalog['prompt']['defaultNoHint']), declined
        declined = commands.invoke('move', str(source), str(destination), 'Replace document', answer=answer, exit_code=1)
        assert json.loads(declined.stdout)['notice'] == commands.catalog['notice']['canceled']
        assert json.loads(declined.stderr)['defaultYes'] is False
        assert commands.run('list') == previous_history
        assert source.read_bytes() == commands.document.read_bytes() and destination.read_bytes() == occupant_bytes()
    outcomes = {}
    for forced in (False, True):
        for source_review, occupant_review in ((False, False), (True, False), (False, True), (True, True)):
            name = f'consent-{forced}-{source_review}-{occupant_review}'
            source, destination = commands.source(name + '-source'), commands.directory / (name + '-destination')
            destination.write_bytes(occupant_bytes())
            commands.configure(([str(source)] if source_review else []) + ([str(destination)] if occupant_review else []))
            arguments = ['move'] + (['--force'] if forced else []) + [str(source), str(destination), 'Replace document']
            finished = not source_review and not occupant_review
            process = commands.invoke(*arguments, answer='' if forced else 'y\n', exit_code=0 if finished else 1)
            assert (process.stderr == '') == forced and (forced or json.loads(process.stderr)['path'] == str(destination))
            moved, deleted = json.loads(process.stdout)['actions']
            assert moved['type'] == 'move' and deleted['type'] == 'delete' and moved['blockerID'] == deleted['id'] > moved['id']
            assert bool(moved.get('reviewRule')) == source_review and bool(deleted.get('reviewRule')) == occupant_review
            assert deleted['status'] == (2 if occupant_review else 1) and moved['status'] == (1 if finished else 2)
            trash_item = commands.directory / 'trash' / deleted['trashID']
            if occupant_review:
                assert destination.read_bytes() == occupant_bytes() and not trash_item.exists()
            else:
                assert trash_item.read_bytes() == occupant_bytes()
            if finished:
                assert destination.read_bytes() == commands.document.read_bytes() and not source.exists()
            else:
                assert source.read_bytes() == commands.document.read_bytes()
                assert occupant_review or not destination.exists()
            outcomes[(forced, source_review, occupant_review)] = (source, destination, moved, deleted)
            for forced_statuses in ([(moved['status'], deleted['status'])],):
                outcomes.setdefault(('statuses', source_review, occupant_review), forced_statuses[0])
                assert outcomes[('statuses', source_review, occupant_review)] == forced_statuses[0]

    commands.configure([])
    source, destination, moved, deleted = outcomes[(False, False, True)]
    approved = commands.run('dispose', str(deleted['id']), 'approve')
    assert {action['id']: action['status'] for action in approved['actions']} == {moved['id']: 1, deleted['id']: 1}, approved
    assert destination.read_bytes() == commands.document.read_bytes() and not source.exists()
    source, destination, moved, deleted = outcomes[(True, False, True)]
    denied = commands.run('dispose', str(deleted['id']), 'deny')
    assert {action['id']: action['status'] for action in denied['actions']} == {moved['id']: 3, deleted['id']: 3}, denied
    assert source.read_bytes() == commands.document.read_bytes() and destination.read_bytes() == occupant_bytes()
    source, destination, moved, deleted = outcomes[(False, True, True)]
    commands.configure([str(source)])
    blocker_alone = commands.run('dispose', str(deleted['id']), 'approve')
    assert blocker_alone['status'] == 1 and blocker_alone['id'] == deleted['id'], blocker_alone
    assert commands.run('view', str(moved['id']))['status'] == 2 and source.exists() and not destination.exists()
    assert commands.run('dispose', str(moved['id']), 'approve')['status'] == 1 and destination.read_bytes() == commands.document.read_bytes()
    source, destination, moved, deleted = outcomes[(True, True, False)]
    fresh_occupant = (Path(__file__).resolve().parents[1] / 'go.mod').read_bytes()
    destination.write_bytes(fresh_occupant)
    refused = commands.invoke('dispose', str(moved['id']), 'approve', exit_code=1)
    assert commands.catalog['error']['fileExists'] in refused.stderr and destination.read_bytes() == fresh_occupant
    assert commands.run('view', str(moved['id']))['status'] == 2 and source.read_bytes() == commands.document.read_bytes()
    print('PASS: an occupied move asks once; yes and force give the same reviewed results and exit statuses')


def approved_items(shared_commands):
    """Check that a changed source prevents approval and that replacing or removing an occupant
    invalidates consent to replace it."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'approved-items')
    edited, unchanged = commands.source('edited document'), commands.source('unchanged document')
    commands.configure([str(edited), str(unchanged)])
    pending_edited, pending_unchanged = (commands.run('delete', str(path), 'Request removal', exit_code=1) for path in (edited, unchanged))
    assert pending_edited['status'] == pending_unchanged['status'] == 2
    edited_bytes = commands.document.read_bytes() + b'\nA line added after the request.\n'
    edited.write_bytes(edited_bytes)
    refused = text_output(commands, 'dispose', str(pending_edited['id']), 'approve', exit_code=1)
    assert commands.catalog['error']['fileChanged'] in refused.stderr and str(edited) in refused.stderr, refused
    refused = commands.invoke('dispose', str(pending_edited['id']), 'approve', exit_code=1)
    assert commands.catalog['error']['fileChanged'] in json.loads(refused.stderr)['error'], refused
    assert commands.run('view', str(pending_edited['id']))['status'] == 2 and edited.read_bytes() == edited_bytes
    assert not (commands.directory / 'trash' / pending_edited['trashID']).exists()
    assert commands.run('dispose', str(pending_unchanged['id']), 'approve')['status'] == 1 and not unchanged.exists()
    assert commands.run('dispose', str(pending_edited['id']), 'deny')['status'] == 3 and edited.read_bytes() == edited_bytes

    waiting_source, released_occupant = commands.source('waiting document'), commands.directory / 'released occupant'
    released_occupant.write_bytes(occupant_bytes())
    commands.configure([str(released_occupant)])
    waiting_move, released_delete = commands.run('move', '--force', str(waiting_source), str(released_occupant), 'Replace document', exit_code=1)['actions']
    assert waiting_move['status'] == released_delete['status'] == 2 and not waiting_move.get('reviewRule')
    replaced_source = replace_with_copy(commands, waiting_source)
    partly_done = commands.invoke('dispose', str(released_delete['id']), 'approve', exit_code=1)
    assert commands.catalog['error']['fileChanged'] in json.loads(partly_done.stderr)['error'] and str(waiting_source) in partly_done.stderr
    assert {action['id']: action['status'] for action in json.loads(partly_done.stdout)['actions']} == {released_delete['id']: 1, waiting_move['id']: 2}
    assert waiting_source.stat().st_ino == replaced_source and not released_occupant.exists()
    assert (commands.directory / 'trash' / released_delete['trashID']).read_bytes() == occupant_bytes()
    refused = commands.invoke('dispose', str(waiting_move['id']), 'approve', exit_code=1)
    assert commands.catalog['error']['fileChanged'] in refused.stderr and commands.run('view', str(waiting_move['id']))['status'] == 2

    commands.configure([])
    for later_item in ('separate copy', 'empty folder', 'nothing'):
        for json_flag in ([], ['--json']):
            source, destination = commands.source('answered-source'), commands.directory / 'answered-destination'
            destination.write_bytes(occupant_bytes())
            previous_history = commands.run('list')
            process = subprocess.Popen([commands.binary, 'move', *json_flag, str(source), str(destination), 'Replace document'], env=commands.environment,
                                       stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            question, later_error_characters = read_question(process, bool(json_flag))
            if later_item == 'separate copy':
                second_occupant = replace_with_copy(commands, destination)
            else:
                destination.unlink()
            if later_item == 'empty folder':
                destination.mkdir()
            process.stdin.write('y\n')
            process.stdin.close()
            assert process.wait(timeout=10) == 1, later_item
            diagnostics = read_remainder(later_error_characters)
            assert process.stdout.read() == '' and commands.catalog['error']['fileChanged'] in diagnostics, (later_item, diagnostics)
            assert source.read_bytes() == commands.document.read_bytes() and commands.run('list') == previous_history, later_item
            if later_item == 'separate copy':
                assert destination.stat().st_ino == second_occupant and destination.read_bytes() == occupant_bytes()
                destination.unlink()
            elif later_item == 'empty folder':
                assert destination.is_dir() and not any(destination.iterdir())
                destination.rmdir()
            else:
                assert not destination.exists()
            if json_flag:
                assert set(json.loads(question)) == {'prompt', 'path', 'defaultYes'} and json.loads(question)['path'] == str(destination), question
            source.unlink()
    print('PASS: a changed item refuses its approval, and a yes answer does not cover an item that replaced the one in the question or a free path')


def replace_with_copy(commands, path):
    """Replace the file with a distinct copy that preserves its bytes and modification time. Return
    the new inode number."""
    earlier = path.stat()
    separate_copy = commands.directory / 'separate copy'
    separate_copy.write_bytes(path.read_bytes())
    os.utime(separate_copy, ns=(earlier.st_atime_ns, earlier.st_mtime_ns))
    copy_number = separate_copy.stat().st_ino
    os.replace(separate_copy, path)
    replaced = path.stat()
    assert replaced.st_ino == copy_number != earlier.st_ino and replaced.st_size == earlier.st_size and replaced.st_mtime_ns == earlier.st_mtime_ns
    return copy_number


def restore_replacement(shared_commands):
    """Check consent, occupant review, and recoverable file locations when restoring to an occupied
    path. Verify that a failed restore cannot replace a later occupant."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'restore-replacement')
    for forced in (False, True):
        consent = ['--force'] if forced else []
        answer = '' if forced else 'y\n'
        commands.configure([])
        source = commands.source(f'restore-{forced}-plain')
        original = commands.run('delete', str(source), 'Retain original document')
        source.write_bytes(occupant_bytes())
        previous_history = commands.run('list')
        for declined_answer in ('n\n', '\n', ''):
            declined = text_output(commands, 'restore', str(original['id']), answer=declined_answer, exit_code=1)
            assert declined.stdout.strip() == commands.catalog['notice']['canceled'] and str(source) in declined.stderr, declined
            assert commands.run('list') == previous_history and source.read_bytes() == occupant_bytes()
            assert (commands.directory / 'trash' / original['trashID']).read_bytes() == commands.document.read_bytes()
        saved_occupant, restored = commands.run('restore', *consent, str(original['id']), answer=answer)['actions']
        assert saved_occupant['type'] == 'delete' and saved_occupant['status'] == 1 and restored['id'] == original['id'] and restored['status'] == 4
        assert source.read_bytes() == commands.document.read_bytes()
        assert (commands.directory / 'trash' / saved_occupant['trashID']).read_bytes() == occupant_bytes()
        assert not (commands.directory / 'trash' / original['trashID']).exists()

        for decision in ('approve', 'deny'):
            commands.configure([])
            source = commands.source(f'restore-{forced}-{decision}')
            original = commands.run('delete', str(source), 'Retain original document')
            source.write_bytes(occupant_bytes())
            commands.configure([str(source)])
            blocked = commands.invoke('restore', *consent, str(original['id']), answer=answer, exit_code=1)
            pending_delete = commands.printed_json(blocked)
            assert pending_delete['type'] == 'delete' and pending_delete['status'] == 2, pending_delete
            assert pending_delete['reviewRule'] == pending_delete['source'] == str(source), pending_delete
            written = json_documents(blocked.stderr)
            assert len(written) == (1 if forced else 2) and written[-1] == {'error': restore_pending_text(commands, pending_delete)}, blocked.stderr
            assert forced or written[0]['path'] == str(source), blocked.stderr
            assert commands.run('view', str(original['id'])) == original and source.read_bytes() == occupant_bytes()
            assert (commands.directory / 'trash' / original['trashID']).read_bytes() == commands.document.read_bytes()
            blocked_text = text_output(commands, 'restore', '--force', str(original['id']), exit_code=1)
            second_pending = commands.run('list', '--status', 'pending')[-1]
            assert blocked_text.stderr == restore_pending_text(commands, second_pending) + '\n', blocked_text
            assert str(second_pending['id']) in blocked_text.stdout.split() or str(second_pending['id']) + ':' in blocked_text.stdout.split()
            commands.run('dispose', str(second_pending['id']), 'deny')
            decided = commands.run('dispose', str(pending_delete['id']), decision)
            assert commands.run('view', str(original['id'])) == original
            if decision == 'approve':
                assert decided['status'] == 1 and not source.exists()
                assert (commands.directory / 'trash' / pending_delete['trashID']).read_bytes() == occupant_bytes()
                assert commands.run('restore', str(original['id']))['status'] == 4
                assert source.read_bytes() == commands.document.read_bytes()
            else:
                assert decided['status'] == 3 and source.read_bytes() == occupant_bytes()
                commands.invoke('restore', '--force', str(original['id']), exit_code=1)
                assert source.read_bytes() == occupant_bytes()

    commands.configure([])
    parent = commands.directory / 'restore-failed-folder'
    parent.mkdir()
    source = parent / 'restore-failed'
    source.write_bytes(commands.document.read_bytes())
    original = commands.run('delete', str(source), 'Retain original document')
    parent.rename(commands.directory / 'restore-failed-folder set aside')
    failed = commands.invoke('restore', str(original['id']), exit_code=1)
    assert commands.catalog['error']['fileTransfer'] in failed.stderr and commands.run('view', str(original['id']))['status'] == 6, failed
    parent.mkdir()
    source.write_bytes(occupant_bytes())
    previous_history = commands.run('list')
    for arguments, answer in ((['restore', str(original['id'])], 'y\n'), (['restore', '--force', str(original['id'])], '')):
        refused = text_output(commands, *arguments, answer=answer, exit_code=1)
        assert refused.stdout == '' and commands.catalog['error']['actionAmbiguous'] in refused.stderr, refused
        assert refused.stderr.count('\n') == 1 and commands.run('list') == previous_history
        assert source.read_bytes() == occupant_bytes()
        assert (commands.directory / 'trash' / original['trashID']).read_bytes() == commands.document.read_bytes()
    print('PASS: restore asks before replacing, preserves the occupant, and waits for a protected one')


def unsaved_replacement(shared_commands):
    """Reject the history insert during replacement and check that the text result identifies the
    occupant in trash."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'unsaved-replacement')
    commands.configure([])
    source, destination = commands.source('unsaved-source'), commands.directory / 'unsaved-destination'
    destination.write_bytes(occupant_bytes())
    commands.run('list')
    database_path = commands.directory / '.saferm' / 'saferm.sqlite'
    with sqlite3.connect(database_path) as database:
        database.execute("CREATE TRIGGER reject_pair BEFORE INSERT ON actions BEGIN SELECT RAISE(FAIL,'pair recording rejected'); END")
    failed = text_output(commands, 'move', '--force', str(source), str(destination), 'Replace document', exit_code=1)
    kept_items = list((commands.directory / 'trash').iterdir())
    assert len(kept_items) == 1 and kept_items[0].read_bytes() == occupant_bytes()
    for shown_value in (str(destination), kept_items[0].name, str(commands.directory / 'trash')):
        assert shown_value in failed.stdout, (shown_value, failed.stdout)
    assert commands.catalog['error']['databaseResult'] in failed.stderr and str(destination) in failed.stderr
    assert source.read_bytes() == commands.document.read_bytes() and not destination.exists()
    print('PASS: an unsaved replacement shows where the occupant is kept')


def command_results(shared_commands):
    """Check CLI exit codes, partial purge results, configuration prompts, and file diagnostics in
    both text and JSON."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'command-results')
    protected, plain = commands.source('protected document'), commands.source('plain document')
    commands.configure([str(protected)])
    pending_process = commands.invoke('delete', str(protected), 'Request removal', exit_code=1)
    assert pending_process.stderr == ''
    pending_id = json.loads(pending_process.stdout)['actions'][0]['id']
    assert commands.run('view', str(pending_id))['status'] == 2 and protected.exists()
    assert [action['id'] for action in commands.run('list', '--status', 'pending')] == [pending_id]
    assert text_output(commands, 'view', str(pending_id)).stdout and text_output(commands, 'list', '--status', 'pending').stdout
    pending_text = text_output(commands, 'delete', str(protected), 'Request removal again', exit_code=1)
    second_pending_id = commands.run('list', '--status', 'pending')[-1]['id']
    assert pending_text.stderr == '' and str(protected) in pending_text.stdout and second_pending_id != pending_id
    restore_pending = text_output(commands, 'restore', str(pending_id), exit_code=1)
    pending_guidance = (commands.catalog['error']['actionPendingDetail']
                        .replace('%w', commands.catalog['error']['actionPending']).replace('%d', str(pending_id)))
    assert restore_pending.stdout == '' and restore_pending.stderr == pending_guidance + '\n', restore_pending
    assert json.loads(commands.invoke('restore', str(pending_id), exit_code=1).stderr) == {'error': pending_guidance}
    missing = text_output(commands, 'restore', '999999', exit_code=1)
    assert commands.catalog['error']['actionMissing'] in missing.stderr and '999999' in missing.stderr
    assert commands.catalog['error']['actionPending'] not in missing.stderr
    assert commands.run('dispose', str(pending_id), 'deny')['status'] == 3
    assert text_output(commands, 'dispose', str(second_pending_id), 'deny').stderr == '' and protected.exists()
    assert commands.run('delete', str(plain), 'Remove document')['status'] == 1
    assert text_output(commands, 'delete', str(commands.source('second plain document')), 'Remove document').stderr == ''

    commands.configure([])
    purged = [commands.run('delete', str(commands.source(f'purged-{index}')), 'Remove document') for index in range(2)]
    kept_move = commands.run('move', str(commands.source('kept-moving')), str(commands.directory / 'kept-moved'), 'Relocate document')
    mixed = commands.run('purge', str(purged[0]['id']), str(kept_move['id']), '999999', exit_code=1)
    assert [(action['id'], action['status']) for action in mixed['actions']] == [(purged[0]['id'], 5)] and len(mixed['problems']) == 2, mixed
    assert str(kept_move['id']) in mixed['problems'][0] and '999999' in mixed['problems'][1], mixed
    mixed_text = text_output(commands, 'purge', str(purged[1]['id']), str(kept_move['id']), '999999', exit_code=1)
    assert mixed_text.stderr == commands.catalog['error']['batchPartial'] + '\n', mixed_text
    assert sum(problem in mixed_text.stdout.splitlines() for problem in mixed['problems']) == 2, mixed_text
    assert commands.run('view', str(purged[1]['id']))['status'] == 5 and (commands.directory / 'kept-moved').exists()

    empty_commands = new_home(shared_commands, 'empty-results')
    assert text_output(empty_commands, 'list').stdout and empty_commands.run('list') == []
    assert empty_commands.run('cleanup').get('removed', []) == [] and text_output(empty_commands, 'cleanup').stdout
    text_output(empty_commands, 'config', '--setup')
    settings = empty_commands.directory / '.saferm' / 'config.toml'
    settings.write_text('retain-period = 12\n')
    assert text_output(empty_commands, 'config', '--setup').stdout and empty_commands.invoke('config', '--setup')
    for arguments in (['config', '--setup', '--reset'], ['config', '--json', '--setup', '--reset']):
        for answer in ('n\n', ''):
            declined = text_output(empty_commands, *arguments, answer=answer, exit_code=1)
            assert commands.catalog['notice']['canceled'] in declined.stdout and settings.read_text() == 'retain-period = 12\n'
    text_output(empty_commands, 'config', '--setup', '--reset', answer='\n')
    assert tomllib.loads(settings.read_text())['retain-period'] != 12

    for occupant in ('directory', 'dangling link'):
        setup_commands = new_home(shared_commands, 'setup-' + occupant.replace(' ', '-'))
        settings = setup_commands.directory / '.saferm' / 'config.toml'
        settings.parent.mkdir()
        if occupant == 'directory':
            settings.mkdir()
        else:
            settings.symlink_to(setup_commands.directory / 'absent.toml')
        for arguments in (['config', '--setup'], ['config', '--json', '--setup']):
            refused = text_output(setup_commands, *arguments, exit_code=1)
            assert refused.stdout == '' and commands.catalog['error']['configRead'] in refused.stderr, refused
        assert settings.is_symlink() if occupant == 'dangling link' else settings.is_dir()

    literal_folder = commands.directory / 'folder with spaces'
    literal_folder.mkdir()
    missing_path = literal_folder / 'back\\slash and space.txt'
    refused = text_output(commands, 'delete', str(missing_path), 'Remove document', exit_code=1)
    assert '"' + str(missing_path) + '"' in refused.stderr and '\\\\' not in refused.stderr, refused.stderr
    assert refused.stderr.count(str(missing_path)) == 1 and commands.catalog['error']['fileInspect'] in refused.stderr, refused.stderr
    refused = commands.invoke('delete', str(missing_path), 'Remove document', exit_code=1)
    decoded_error = json.loads(refused.stderr)['error']
    assert '"' + str(missing_path) + '"' in decoded_error and decoded_error.count(str(missing_path)) == 1, refused.stderr

    held_folder = commands.directory / 'held folder'
    held_folder.mkdir()
    held_source = held_folder / 'held document'
    held_source.write_bytes(commands.document.read_bytes())
    held_mode = held_folder.stat().st_mode
    if os.name == 'nt':
        subprocess.run(['icacls', str(held_folder), '/deny', '*S-1-1-0:(DC)'], check=True, stdout=subprocess.DEVNULL)
    else:
        held_folder.chmod(0o500)
    try:
        held_failures = [text_output(commands, 'move', str(held_source), str(commands.directory / 'received document'), 'Relocate document', exit_code=1).stderr,
                         json.loads(commands.invoke('move', str(held_source), str(commands.directory / 'received document'), 'Relocate document', exit_code=1).stderr)['error']]
    finally:
        if os.name == 'nt':
            subprocess.run(['icacls', str(held_folder), '/remove:d', '*S-1-1-0'], check=True, stdout=subprocess.DEVNULL)
        else:
            held_folder.chmod(held_mode)
    for held_failure in held_failures:
        assert held_failure.count(commands.catalog['error']['fileTransfer']) == 1 and held_failure.count(str(held_source)) == 1, held_failure
    assert held_source.read_bytes() == commands.document.read_bytes() and not (commands.directory / 'received document').exists()

    failing_source = literal_folder / ('failing document.txt' if os.name == 'nt' else 'failing back\\slash document.txt')
    failing_source.write_bytes(commands.document.read_bytes())
    trash_parent = commands.directory / 'restricted-trash-parent'
    trash_parent.mkdir()
    (commands.directory / '.saferm' / 'config.toml').write_text('trash-path = ' + json.dumps(str(trash_parent / 'trash')) + '\n')
    previous_mode = trash_parent.stat().st_mode
    if os.name == 'nt':
        subprocess.run(['icacls', str(trash_parent), '/deny', '*S-1-1-0:(AD)'], check=True, stdout=subprocess.DEVNULL)
    else:
        trash_parent.chmod(0o500)
    try:
        failed = commands.run('delete', str(failing_source), 'Remove document', exit_code=1)
    finally:
        if os.name == 'nt':
            subprocess.run(['icacls', str(trash_parent), '/remove:d', '*S-1-1-0'], check=True, stdout=subprocess.DEVNULL)
        else:
            trash_parent.chmod(previous_mode)
        commands.configure([])
    assert failed['status'] == 6 and failing_source.read_bytes() == commands.document.read_bytes(), failed
    with sqlite3.connect(commands.directory / '.saferm' / 'saferm.sqlite') as database:
        recorded_failure = database.execute('SELECT failure FROM actions WHERE action_id=?', (failed['id'],)).fetchone()[0]
    assert json.dumps(str(failing_source)) in recorded_failure and '\\\\' in recorded_failure, recorded_failure
    for shown_failure in (commands.run('view', str(failed['id']))['failure'], text_output(commands, 'view', str(failed['id'])).stdout):
        assert '"' + str(failing_source) + '"' in shown_failure and json.dumps(str(failing_source)) not in shown_failure, shown_failure
    print('PASS: exit statuses, pending guidance, partial purge results, and literal paths in diagnostics')


def notification_preference(shared_commands):
    """Check that disabling CLI notifications suppresses messages to the listener while preserving all
    pending requests in history."""
    # Kind: permanent.
    saved_records = []
    for no_notify in (False, True):
        commands = new_home(shared_commands, f'notification-{no_notify}')
        commands.configure([])
        files = {name: commands.source(name) for name in ('protected', 'moving', 'destination', 'original')}
        original = commands.run('delete', str(files['original']), 'Retain original document')
        files['original'].write_bytes(occupant_bytes())
        write_settings(commands, files.values(), 'cli-no-notify = true\n' if no_notify else '')
        with socket.socket() as listener:
            listener.bind(('127.0.0.1', 0))
            listener.listen()
            address = '127.0.0.1:' + str(listener.getsockname()[1])
            (commands.directory / '.saferm' / 'notifications.json').write_text(json.dumps({'address': address, 'token': 'test-token'}))
            pending = commands.run('delete', '--requester', 'GUI', str(files['protected']), 'Request removal', exit_code=1)
            assert_notifications(listener, [] if no_notify else [pending['id']])
            moved, deleted = commands.run('move', '--force', str(files['moving']), str(files['destination']), 'Replace document', exit_code=1)['actions']
            assert_notifications(listener, [] if no_notify else [deleted['id'], moved['id']])
            blocked = commands.printed_json(commands.invoke('restore', '--force', str(original['id']), exit_code=1))
            assert_notifications(listener, [] if no_notify else [blocked['id']])
        saved_records.append([(action['type'], action['status'], Path(action['reviewRule']).name) for action in (pending, moved, deleted, blocked)])
        assert all(action == commands.run('view', str(action['id'])) for action in (pending, moved, deleted, blocked))
        assert all(path.exists() for path in files.values())
    assert saved_records[0] == saved_records[1] and all(status == 2 for _, status, _ in saved_records[0]), saved_records
    print('PASS: cli-no-notify keeps pending command-line actions from the notifier and changes nothing else')


def help_options(shared_commands):
    """Check the force, list, and version help text against the corresponding options and the default
    list limit."""
    # Kind: permanent.
    commands = new_home(shared_commands, 'help-options')
    for name, options in (('move', ('--force', '-f')), ('restore', ('--force', '-f')), ('list', ('--limit', '--type', '--status'))):
        page = text_output(commands, 'help', name).stdout
        assert all(option in page for option in options), (name, page)
    template_text = (Path(__file__).resolve().parents[1] / 'cmd' / 'saferm' / 'templates' / 'appstrings.tmpl').read_text()
    limit_text = template_text.split('{{define "flag.limit"}}')[1].split('{{end}}')[0].replace('`', '')
    limit_lines = [page_line.strip() for page_line in text_output(commands, 'help', 'list').stdout.splitlines() if page_line.strip().startswith('--limit <count>')]
    assert len(limit_lines) == 1 and limit_lines[0].removeprefix('--limit <count>').strip() == limit_text, limit_lines
    assert str(commands.run('config', '--default')['listLimit']) in re.findall(r'[0-9]+', limit_text), limit_text
    root_page = text_output(commands, 'help').stdout
    assert all(shown in root_page for shown in ('version', '--version', '-v')), root_page
    assert text_output(commands, 'help', 'version').stdout == text_output(commands, 'version', '--help').stdout != root_page
    print('PASS: move and restore help list force, list help lists its limit and filters, and root help lists version')


if __name__ == '__main__':
    commands = Commands(*sys.argv[1:])
    baseline(commands)
    occupied_move_question(commands)
    completed_record(commands)
    request_push(commands)
    unreused_ids(commands)
    restore_preservation(commands)
    restore_review(commands)
    restore_recording_failures(commands)
    commands.configure([])
    with socket.socket() as listener:
        listener.bind(('127.0.0.1', 0))
        listener.listen()
        address = '127.0.0.1:' + str(listener.getsockname()[1])
        (commands.directory / '.saferm' / 'notifications.json').write_text(json.dumps({'address': address, 'token': 'test-token'}))
        move_replacement(commands, listener)
        move_review(commands, listener)
        move_linked_decisions(commands, listener)
        move_delete_denial(commands, listener)
        move_transfer_failure(commands, listener)
        move_repeated_destination(commands, listener)
        move_recording_failure(commands, listener)
        move_preparation(commands, listener)
        replacement_trash_location(commands, listener)
    # The next case runs with no configuration file, and the cases after it send no notifications.
    (commands.directory / '.saferm' / 'config.toml').unlink()
    (commands.directory / '.saferm' / 'notifications.json').unlink()
    empty_builtin_list(commands)
    omitted_or_blank_trash_path(commands)
    omitted_retain_period(commands)
    invalid_retain_period(commands)
    invalid_trash_path(commands)
    terminal_error_color(commands)
    name_and_path_patterns(commands)
    folder_contents_protected(commands)
    bracket_folder_name(commands)
    linked_patterns(commands)
    letter_case(commands)
    recorded_pattern(commands)
    folder_requests(commands)
    unfollowed_link(commands)
    unreadable_folders(commands)
    occupant_contents(commands)
    malformed_pattern(commands)
    action_lists(commands)
    execution_before_recording(commands)
    root_command_line(commands)
    version_forms(commands)
    list_rows(commands)
    list_limits(commands)
    preference_settings(commands)
    directory_moves(commands)
    same_file_moves(commands)
    replacement_consent(commands)
    approved_items(commands)
    restore_replacement(commands)
    unsaved_replacement(commands)
    command_results(commands)
    notification_preference(commands)
    help_options(commands)
