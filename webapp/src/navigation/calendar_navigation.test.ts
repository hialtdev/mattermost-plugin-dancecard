import {readFileSync, readdirSync} from 'fs';
import path from 'path';

import {createMemoryHistory} from 'history';
import ts from 'typescript';

import {simulateDesktopHistory} from 'components/agenda/test_utils';

test('the desktop fixture reproduces the host losing search from an object push', () => {
    const history = createMemoryHistory();
    simulateDesktopHistory(history);
    history.push({pathname: '/team/channels/town-square', search: '?create=1'});
    expect(history.location.pathname).toBe('/team/channels/town-square');
    expect(history.location.search).toBe('');
});

test('all Dancecard history navigation goes through the desktop-safe helper', () => {
    const root = path.resolve(__dirname, '..');
    const violations: string[] = [];
    const scan = (directory: string) => {
        for (const entry of readdirSync(directory, {withFileTypes: true})) {
            const filename = path.join(directory, entry.name);
            if (entry.isDirectory()) {
                scan(filename);
            } else if ((/\.tsx?$/).test(filename) && !(/\.(test|d)\.tsx?$|test_utils\.tsx?$/).test(filename)) {
                const file = ts.createSourceFile(filename, readFileSync(filename, 'utf8'), ts.ScriptTarget.Latest, true);
                const visit = (node: ts.Node) => {
                    if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression) &&
                        node.expression.expression.getText(file) === 'history' &&
                        ['push', 'replace'].includes(node.expression.name.text) &&
                        (filename !== path.join(__dirname, 'calendar_navigation.ts') || node.expression.name.text !== 'replace')) {
                        violations.push(`${path.relative(root, filename)}:${file.getLineAndCharacterOfPosition(node.getStart(file)).line + 1}`);
                    }
                    ts.forEachChild(node, visit);
                };
                visit(file);
            }
        }
    };
    scan(root);
    expect(violations).toEqual([]);
});
