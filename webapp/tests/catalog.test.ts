import {readFileSync, readdirSync} from 'fs';
import path from 'path';

import ts from 'typescript';

// Read the real catalog: Jest maps UI JSON imports to its fixture catalog.
const root = path.resolve(__dirname, '../src');
const catalog: Record<string, string> = JSON.parse(readFileSync(path.resolve(__dirname, '../i18n/en.json'), 'utf8'));
type Message = {id: string; fallback?: string; file: string};

function sources(directory: string): string[] {
    return readdirSync(directory, {withFileTypes: true}).flatMap((entry) => {
        const file = path.join(directory, entry.name);
        if (entry.isDirectory()) {
            return sources(file);
        }
        return (/\.(ts|tsx)$/).test(file) && !(/\.(test|d)\.tsx?$/).test(file) ? [file] : [];
    });
}

function literal(node?: ts.Node): string | undefined {
    if (node && ts.isJsxExpression(node)) {
        return literal(node.expression);
    }
    return node && ts.isStringLiteralLike(node) ? node.text : undefined;
}

function messages(file: string): Message[] {
    const source = ts.createSourceFile(file, readFileSync(file, 'utf8'), ts.ScriptTarget.Latest, true);
    const found: Message[] = [];
    const add = (id?: string, fallback?: string) => {
        if (id) {
            found.push({id, fallback, file: path.relative(root, file)});
        }
    };
    const visit = (node: ts.Node) => {
        if (ts.isObjectLiteralExpression(node)) {
            const fields = new Map(node.properties.filter(ts.isPropertyAssignment).map((prop) => [prop.name.getText(source), literal(prop.initializer)]));
            if (fields.has('defaultMessage')) {
                add(fields.get('id'), fields.get('defaultMessage'));
            }
        } else if ((ts.isJsxSelfClosingElement(node) || ts.isJsxOpeningElement(node)) && node.tagName.getText(source) === 'FormattedMessage') {
            const fields = new Map(node.attributes.properties.filter(ts.isJsxAttribute).map((attr) => [attr.name.getText(source), literal(attr.initializer)]));
            add(fields.get('id'), fields.get('defaultMessage'));
        } else if (ts.isCallExpression(node) && ['label', 'fieldLabel'].includes(node.expression.getText(source))) {
            add(literal(node.arguments[0]), literal(node.arguments[1]));
        }
        ts.forEachChild(node, visit);
    };
    visit(source);
    return found;
}

test('every statically declared UI message has an English catalog entry matching its fallback', () => {
    const declared = sources(root).flatMap(messages);
    expect(declared.length).toBeGreaterThan(70);
    for (const message of declared) {
        expect({id: message.id, file: message.file, text: catalog[message.id]}).toEqual({id: message.id, file: message.file, text: message.fallback ?? expect.any(String)});
        expect(catalog[message.id]).not.toBe('');
    }
});
