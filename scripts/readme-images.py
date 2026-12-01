#!/usr/bin/env python3
"""Capture the README screenshots in both light and dark mode.

Create an example history in a new test home and save three framed images per color
scheme. They show the Operations page, a pending move with its details open, and
three deletes that can be restored, were denied, or have already been restored.

Use the server-mode app, CLI, and Python environment prepared by `wails3 task test:desktop`.
Select the repository's images directory as the output to replace the published screenshots.

Usage: readme-images.py <server-mode saferm-app> <saferm> <new work directory> <output directory>
"""
import importlib.util
from pathlib import Path
import sys

from playwright.sync_api import expect, sync_playwright

# Desktop test tools used to prepare and photograph the example history.
# - desktop_spec locates the desktop checks beside this script.
# - desktop_checks provides the test home, browser, and history controls.
desktop_spec = importlib.util.spec_from_file_location('desktop_checks', Path(__file__).with_name('desktop-checks.py'))
desktop_checks = importlib.util.module_from_spec(desktop_spec)
desktop_spec.loader.exec_module(desktop_checks)

# Screenshot settings for the operations list and its detail views.
# - WINDOW_WIDTH and WINDOW_HEIGHT set the full-window capture size in CSS pixels.
# - TALL_WINDOW_HEIGHT leaves room for the records used in close-ups.
# - CAPTURE_SCALE sets the number of image pixels per CSS pixel.
# - RESTING_POINTER places the pointer clear of the history controls.
# - FRAME_EDGES gives the border color for each color scheme.
WINDOW_WIDTH = 980
WINDOW_HEIGHT = 710
TALL_WINDOW_HEIGHT = 1100
CAPTURE_SCALE = 2
RESTING_POINTER = (700, 5)
FRAME_EDGES = {'light': 'rgba(27, 38, 55, 0.16)', 'dark': 'rgba(255, 255, 255, 0.16)'}


def record_example_history(example_home):
    """Create the example files and operation history in the supplied test home.

    Return the original records for the pending move, the delete still available
    to restore, and the delete restored while preparing the history, in that order.
    """
    # The example projects sit under one folder with a very long name, so that the list drops
    # that folder and everything before it from the paths.
    projects = example_home.directory / ('example-projects-' + 'kept-out-of-view-' * 7 + 'by-the-list')

    def make_file(relative_path):
        """Create a sample file and any missing parent directories under the projects directory, then
        return its path as text."""
        file_path = projects / relative_path
        file_path.parent.mkdir(parents=True, exist_ok=True)
        file_path.write_text('example\n')
        return str(file_path)

    example_home.configure(['*.sql'])
    example_home.run_saferm('delete', make_file('api/notes.txt'), 'Scratch notes from the first import')
    restored_delete = example_home.run_saferm('delete', make_file('shop/public/old-logo.svg'), 'Replaced by the new logo', '--requester', 'Claude Code')
    example_home.run_saferm('restore', str(restored_delete['id']))
    denied_delete = example_home.run_saferm('delete', make_file('api/migrations/0007_draft.sql'), 'Draft migration superseded by 0008',
                                            '--requester', 'Codex', exit_code=1)
    example_home.run_saferm('dispose', str(denied_delete['id']), 'deny')
    example_home.configure([])
    restorable_delete = example_home.run_saferm('delete', make_file('api/tmp/import-2026-10.csv'),
                                                'Already imported into the ledger', '--requester', 'Claude Code')
    (projects / 'shop' / 'src' / 'checkout').mkdir(parents=True)
    example_home.run_saferm('move', make_file('shop/src/cart.ts'), str(projects / 'shop' / 'src' / 'checkout' / 'cart.ts'),
                            'Group the cart module with checkout', '--requester', 'Claude Code')
    for folder_path, reason in (('api/dist', 'Clear build output before the release'),
                                ('shop/coverage', 'Remove the generated coverage report'),
                                ('shop/.next', 'Clear a stale Next.js build cache')):
        make_file(folder_path + '/generated.txt')
        example_home.run_saferm('delete', str(projects / folder_path), reason, '--requester', 'Codex')
    example_home.configure(['.env*'])
    example_home.run_saferm('delete', make_file('shop/.env.production'), 'Values now come from the hosting dashboard',
                            '--requester', 'Codex', exit_code=1)
    pending_move = example_home.run_saferm('move', make_file('api/.env'), str(projects / 'api' / '.env.example'),
                                           'Make a template from the local env file', '--requester', 'Claude Code', exit_code=1)
    return pending_move, restorable_delete, restored_delete


def capture_views(desktop, example_home, pending_move, first_shown_delete, last_shown_delete, capture_directory, color_scheme):
    """Capture the operations list, pending move details, and selected delete records in the supplied
    color scheme. Save the three PNG files to the capture directory and return their paths in that
    order."""
    labels = desktop.labels
    browser_page = desktop.browser.new_page(viewport={'width': WINDOW_WIDTH, 'height': WINDOW_HEIGHT}, color_scheme=color_scheme, device_scale_factor=CAPTURE_SCALE)
    example_home.pages.append(browser_page)
    browser_page.goto(example_home.address)
    expect(browser_page.get_by_role('button', name=labels['refresh'], exact=True)).to_be_visible()

    def settle():
        """Move the pointer off the list and pause before capturing the page."""
        browser_page.mouse.move(*RESTING_POINTER)
        browser_page.wait_for_timeout(900)

    def capture(view_name, clip=None):
        """Save the current view as a PNG in the capture directory, cropping to the supplied rectangle
        when present, and return the file path."""
        capture_file = capture_directory / ('app-' + view_name + '-' + color_scheme + '.png')
        browser_page.screenshot(path=str(capture_file), clip=clip)
        return capture_file

    def clip_rows(top_box, bottom_row):
        """Return a clipping rectangle spanning the list width from the supplied top edge to the
        bottom of the final row."""
        bottom_box = bottom_row.bounding_box()
        return {'x': list_box['x'], 'y': top_box['y'], 'width': list_box['width'], 'height': bottom_box['y'] + bottom_box['height'] - top_box['y']}

    settle()
    capture_files = [capture('operations')]

    browser_page.set_viewport_size({'width': WINDOW_WIDTH, 'height': TALL_WINDOW_HEIGHT})
    list_box = browser_page.get_by_role('table').bounding_box()
    details_control = desktop_checks.find_details_control(browser_page, labels, pending_move['id'])
    details_control.click()
    settle()
    details_row = desktop_checks.find_row(browser_page, labels, pending_move['id']).locator('xpath=following-sibling::tr[1]')
    capture_files.append(capture('details', clip_rows(list_box, details_row)))
    details_control.click()
    settle()

    first_shown_row = desktop_checks.find_row(browser_page, labels, first_shown_delete['id'])
    last_shown_row = desktop_checks.find_row(browser_page, labels, last_shown_delete['id'])
    capture_files.append(capture('restore', clip_rows(first_shown_row.bounding_box(), last_shown_row)))
    browser_page.close()
    example_home.pages.remove(browser_page)
    return capture_files


def frame_capture(desktop, capture_file, color_scheme, output_directory):
    """Frame the source PNG in the supplied color scheme.

    - Write an HTML file beside the source image and open it in the browser.
    - Save the framed PNG under its original name in the output directory.
    """
    framing_file = capture_file.with_suffix('.html')
    framing_file.write_text(
        '<body style="margin:0;background:transparent"><div id="frame" style="display:inline-block;padding:14px 18px 22px">'
        '<img src="' + capture_file.name + '" style="display:block;zoom:' + str(1 / CAPTURE_SCALE) + ';border-radius:20px;border:2px solid '
        + FRAME_EDGES[color_scheme] + ';box-shadow:0 12px 36px rgba(15, 23, 42, 0.18)"></div></body>')
    framing_page = desktop.browser.new_page(device_scale_factor=CAPTURE_SCALE)
    framing_page.goto(framing_file.as_uri())
    framing_page.locator('#frame img').evaluate('image => image.decode()')
    framing_page.locator('#frame').screenshot(path=str(output_directory / capture_file.name), omit_background=True)
    framing_page.close()


if __name__ == '__main__':
    application, command, work_directory, output_directory = sys.argv[1:]
    output_directory = Path(output_directory).resolve()
    output_directory.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as playwright:
        browser = desktop_checks.open_browser(playwright)
        # The harness copies a document into its cases. This script makes its own files, so any existing file serves.
        desktop = desktop_checks.Desktop(application, command, work_directory, __file__, browser)
        with desktop.make_home('readme-images') as example_home:
            pending_move, first_shown_delete, last_shown_delete = record_example_history(example_home)
            example_home.open()
            for color_scheme in FRAME_EDGES:
                for capture_file in capture_views(desktop, example_home, pending_move, first_shown_delete, last_shown_delete, desktop.directory, color_scheme):
                    frame_capture(desktop, capture_file, color_scheme, output_directory)
                    print('saved', output_directory / capture_file.name)
        browser.close()
