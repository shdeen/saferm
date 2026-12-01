import { describe, expect, it } from 'vitest';
import {
  countSharedEndingNames,
  findPathRoot,
  listPathForms,
  pickMoveForms,
  pickPathForm,
} from './paths';

/** Returns the directory text of each form of the path, from the whole path to the shortest form. */
function listDirectories(path: string) {
  return listPathForms(path).map(function formDirectory(form) {
    return form.directory;
  });
}

describe('Path forms', function pathFormTests() {
  // Kind: permanent. The first form is the whole path; each later form drops one more leading directory behind an ellipsis, down to the parent.
  it.each([
    [
      '/Users/dana/work/drafts/brief.txt',
      ['/Users/dana/work/drafts/', '…/dana/work/drafts/', '…/work/drafts/', '…/drafts/'],
    ],
    [
      'C:\\Users\\dana\\drafts\\brief.txt',
      ['C:\\Users\\dana\\drafts\\', '…\\dana\\drafts\\', '…\\drafts\\'],
    ],
    ['C:/Users/dana/drafts/brief.txt', ['C:/Users/dana/drafts/', '…/dana/drafts/', '…/drafts/']],
    [
      '\\\\server\\share\\team\\drafts\\brief.txt',
      ['\\\\server\\share\\team\\drafts\\', '…\\drafts\\'],
    ],
    ['\\\\?\\C:\\data\\logs\\brief.txt', ['\\\\?\\C:\\data\\logs\\', '…\\logs\\']],
    [
      '\\\\?\\UNC\\server\\share\\team\\drafts\\brief.txt',
      ['\\\\?\\UNC\\server\\share\\team\\drafts\\', '…\\drafts\\'],
    ],
  ])('lists the forms of %s from the whole path to its parent', function shorterForms(path, forms) {
    expect(listDirectories(path)).toEqual(forms);
    for (const form of listPathForms(path)) expect(form.name).toBe('brief.txt');
  });

  // Kind: permanent. A file in a root, or in a folder directly under a root, has one form: the whole path.
  it.each([
    ['/.file', '/', '.file'],
    ['/tmp/brief.txt', '/tmp/', 'brief.txt'],
    ['C:\\notes.txt', 'C:\\', 'notes.txt'],
    ['D:\\data\\notes.txt', 'D:\\data\\', 'notes.txt'],
    ['\\\\server\\share\\notes.txt', '\\\\server\\share\\', 'notes.txt'],
    ['\\\\?\\C:\\notes.txt', '\\\\?\\C:\\', 'notes.txt'],
    ['\\\\?\\UNC\\server\\share\\notes.txt', '\\\\?\\UNC\\server\\share\\', 'notes.txt'],
  ])(
    'prints %s whole, as its root or parent and its name',
    function wholePath(path, directory, name) {
      expect(listPathForms(path)).toEqual([{ directory, name }]);
    },
  );

  // Kind: permanent. Every form keeps the entire parent and the entire name, however long they are.
  it('keeps the entire parent and name in every form', function entireSuffix() {
    const parent = 'exported-spreadsheets-and-charts-' + 'for-the-quarterly-review-'.repeat(6);
    const name = 'revenue-forecast-' + 'by-region-and-product-line-'.repeat(8) + 'final.xlsx';
    const path = `/Users/dana/projects/${parent}/${name}`;
    const forms = listPathForms(path);
    expect(forms.length).toBeGreaterThan(1);
    expect(forms[0].directory + forms[0].name).toBe(path);
    expect(forms.at(-1)).toEqual({ directory: `…/${parent}/`, name });
    for (const form of forms)
      expect((form.directory + form.name).endsWith(`/${parent}/${name}`)).toBe(true);
  });

  // Kind: permanent. On a Unix path only the forward slash separates names, so a backslash stays inside its name.
  it('leaves a backslash inside the name of a Unix path', function unixBackslash() {
    expect(listPathForms('/home/notes/a\\b.txt')).toEqual([
      { directory: '/home/notes/', name: 'a\\b.txt' },
      { directory: '…/notes/', name: 'a\\b.txt' },
    ]);
  });

  // Kind: permanent. Each later form is shorter than the one before it.
  it('orders the forms from longest to shortest', function decreasingLength() {
    const lengths = listPathForms('/Users/dana/a/bb/ccc/dddd/brief.txt').map(
      function formLength(form) {
        return (form.directory + form.name).length;
      },
    );
    expect(lengths.length).toBeGreaterThan(1);
    expect(lengths).toEqual(
      [...lengths].sort(function longestFirst(left, right) {
        return right - left;
      }),
    );
    expect(new Set(lengths).size).toBe(lengths.length);
  });

  // Kind: permanent. A form that keeps the root puts the ellipsis after the drive or share, so two ends on different volumes stay distinct.
  it.each([
    [
      'C:\\Users\\dana\\drafts\\brief.txt',
      ['C:\\Users\\dana\\drafts\\', 'C:\\…\\dana\\drafts\\', 'C:\\…\\drafts\\'],
    ],
    [
      '\\\\server\\share\\team\\drafts\\brief.txt',
      ['\\\\server\\share\\team\\drafts\\', '\\\\server\\share\\…\\drafts\\'],
    ],
    ['D:\\a\\drafts\\brief.txt', ['D:\\a\\drafts\\']],
  ])('keeps the root of %s in its shorter forms on request', function rootKept(path, forms) {
    expect(
      listPathForms(path, true).map(function formDirectory(form) {
        return form.directory;
      }),
    ).toEqual(forms);
  });

  // Kind: permanent. The root of a path is its Unix root, its drive, or its share.
  it.each([
    ['/Users/dana/brief.txt', '/'],
    ['C:\\Users\\dana\\brief.txt', 'C:\\'],
    ['d:/data/brief.txt', 'd:/'],
    ['\\\\server\\share\\team\\brief.txt', '\\\\server\\share\\'],
    ['\\\\?\\C:\\data\\brief.txt', '\\\\?\\C:\\'],
    ['\\\\?\\UNC\\server\\share\\brief.txt', '\\\\?\\UNC\\server\\share\\'],
    ['notes/brief.txt', ''],
  ])('finds the root of %s', function pathRoot(path, root) {
    expect(findPathRoot(path)).toBe(root);
  });
});

describe('Names that two paths share', function sharedNameTests() {
  // Kind: permanent. The names that two paths share at their ends are counted from the last name back, up to the first pair that differs.
  it.each([
    ['/Users/dana/2025/reports/drafts/tax.txt', '/Users/dana/2026/reports/drafts/tax.txt', 3],
    ['/Users/dana/drafts/brief.txt', '/Users/dana/sent/brief.txt', 1],
    ['/Users/dana/drafts/brief.txt', '/Users/dana/drafts/report.txt', 0],
    ['C:\\work\\2025\\drafts\\tax.txt', 'D:/work/2026/drafts/tax.txt', 2],
    ['C:\\work\\drafts\\tax.txt', 'D:\\work\\drafts\\tax.txt', 3],
  ])(
    'counts the ending names that %s and %s share',
    function sharedNames(firstPath, secondPath, count) {
      expect(countSharedEndingNames(firstPath, secondPath)).toBe(count);
      expect(countSharedEndingNames(secondPath, firstPath)).toBe(count);
    },
  );

  // Kind: permanent. A path that must keep more of its last names than the parent and the name has no form that drops any of them.
  it.each([
    [
      3,
      [
        '/Users/dana/2025/reports/drafts/',
        '…/dana/2025/reports/drafts/',
        '…/2025/reports/drafts/',
        '…/reports/drafts/',
      ],
    ],
    [
      4,
      ['/Users/dana/2025/reports/drafts/', '…/dana/2025/reports/drafts/', '…/2025/reports/drafts/'],
    ],
    [5, ['/Users/dana/2025/reports/drafts/', '…/dana/2025/reports/drafts/']],
    [9, ['/Users/dana/2025/reports/drafts/']],
    [
      1,
      [
        '/Users/dana/2025/reports/drafts/',
        '…/dana/2025/reports/drafts/',
        '…/2025/reports/drafts/',
        '…/reports/drafts/',
        '…/drafts/',
      ],
    ],
  ])('keeps the last %i names in every form', function keptNames(keptNameCount, directories) {
    expect(
      listPathForms('/Users/dana/2025/reports/drafts/tax.txt', false, keptNameCount).map(
        function formDirectory(pathForm) {
          return pathForm.directory;
        },
      ),
    ).toEqual(directories);
  });
});

describe('Path forms of unusual paths', function unusualPathTests() {
  /**
   * Checks that the first form preserves the path and each shorter form keeps the expected
   * root prefix, parent, and name.
   */
  function expectSoundForms(path: string, keepsRoot: boolean) {
    const pathForms = listPathForms(path, keepsRoot);
    const wholeForm = pathForms[0];
    expect(wholeForm.directory + wholeForm.name).toBe(path);
    const pathRoot = findPathRoot(path);
    const parentStart = wholeForm.directory.slice(0, -1).search(/[^\\/]*$/);
    const parentAndName = path.slice(Math.max(parentStart, pathRoot.length));
    for (const [formIndex, shorterForm] of pathForms.entries()) {
      if (formIndex === 0) continue;
      const formText = shorterForm.directory + shorterForm.name;
      expect(formText.startsWith((keepsRoot ? pathRoot : '') + '…')).toBe(true);
      expect(formText.endsWith(parentAndName)).toBe(true);
      expect(shorterForm.name).toBe(wholeForm.name);
      const previousForm = pathForms[formIndex - 1];
      expect(formText.length).toBeLessThan((previousForm.directory + previousForm.name).length);
    }
  }

  // Kind: permanent. A path that is empty, relative, a bare root, or irregular in its separators still has its whole text as its first form, and every shorter form keeps its parent and name.
  it.each([
    '',
    'brief.txt',
    'notes/drafts/brief.txt',
    '/',
    'C:\\',
    '\\\\server\\share\\',
    '/Users/dana/drafts/',
    '/Users//dana///drafts/brief.txt',
    'C:\\Users\\\\dana\\drafts\\brief.txt',
    '/Users/dana/…/brief.txt',
    '/Users/dana/a folder/naïve résumé.txt',
  ])('keeps the forms of %j sound', function unusualPath(path) {
    expectSoundForms(path, false);
    expectSoundForms(path, true);
  });

  // Kind: permanent. The same holds for paths built from arbitrary names under each kind of root.
  it('keeps the forms of generated paths sound', function generatedPaths() {
    const pathRoots = ['/', '', 'C:\\', 'd:/', '\\\\server\\share\\', '\\\\?\\C:\\'];
    const nameCharacters = 'ab.- _é…\\Z9';
    let generatorState = 20261128;
    /** Advances the test generator and returns the next number below the supplied limit. */
    function nextNumber(below: number) {
      generatorState = (generatorState * 1103515245 + 12345) % 2147483648;
      return generatorState % below;
    }
    for (let pathNumber = 0; pathNumber < 500; pathNumber++) {
      const pathRoot = pathRoots[nextNumber(pathRoots.length)];
      const separator = pathRoot.includes('\\') ? '\\' : '/';
      const pathNames: string[] = [];
      for (let nameNumber = nextNumber(7); nameNumber >= 0; nameNumber--) {
        let pathName = '';
        for (let characterNumber = nextNumber(12); characterNumber >= 0; characterNumber--)
          pathName += nameCharacters[nextNumber(nameCharacters.length)];
        pathNames.push(pathName);
      }
      const path = pathRoot + pathNames.join(separator);
      expectSoundForms(path, false);
      expectSoundForms(path, true);
    }
  });
});

describe('Choice of a path form by width', function formChoiceTests() {
  // Kind: permanent. One path takes its longest form that is no wider than its space, and its shortest form when none is.
  it.each([
    [500, 0],
    [264, 0],
    [200, 2],
    [144, 3],
    [100, 3],
  ])('picks for a space of %i the form at index %i', function singlePath(limit, formIndex) {
    expect(pickPathForm([264, 224, 184, 144], limit)).toBe(formIndex);
  });

  // Kind: permanent. The two ends of a move share one line whenever their shortest forms fit it with the gap between them. The pair that is picked fits the line, and it is the two whole paths when those fit.
  it.each([500, 480, 440, 400, 370, 360])(
    'picks for a line of %i a pair of forms that fits it',
    function fittingPair(lineWidth) {
      const sourceWidths = [240, 200, 160];
      const destinationWidths = [220, 180];
      const gapWidth = 20;
      const pickedForms = pickMoveForms(sourceWidths, destinationWidths, lineWidth, gapWidth)!;
      expect(pickedForms).toBeDefined();
      expect(
        sourceWidths[pickedForms.sourceIndex] +
          destinationWidths[pickedForms.destinationIndex] +
          gapWidth,
      ).toBeLessThanOrEqual(lineWidth);
      if (sourceWidths[0] + destinationWidths[0] + gapWidth <= lineWidth)
        expect(pickedForms).toEqual({ sourceIndex: 0, destinationIndex: 0 });
    },
  );

  // Kind: permanent. When the shortest forms of the two ends do not fit one line together, no pair is picked.
  it('picks no pair when the shortest forms do not fit one line', function noPair() {
    expect(pickMoveForms([240, 200, 160], [220, 180], 359, 20)).toBeUndefined();
  });
});
