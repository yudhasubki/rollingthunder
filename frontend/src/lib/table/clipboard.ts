export function quoteSqlIdentifier(identifier: string, driver = 'postgres'): string {
	const parts = identifier
		.split('.')
		.map((part) => part.trim())
		.filter(Boolean);
	const normalizedDriver = driver.trim().toLowerCase();

	return parts
		.map((part) => {
			if (normalizedDriver === 'mysql' || normalizedDriver === 'mariadb') {
				return `\`${part.replace(/`/g, '``')}\``;
			}
			if (normalizedDriver === 'sqlserver' || normalizedDriver === 'mssql') {
				return `[${part.replace(/\]/g, ']]')}]`;
			}
			return `"${part.replace(/"/g, '""')}"`;
		})
		.join('.');
}

export function formatSqlLiteral(value: unknown): string {
	if (value === null || value === undefined) return 'NULL';
	if (typeof value === 'boolean') return value ? 'TRUE' : 'FALSE';
	if (typeof value === 'number') {
		return Number.isFinite(value) ? String(value) : 'NULL';
	}
	if (typeof value === 'object') {
		try {
			const serialized = JSON.stringify(value);
			return `'${serialized.replace(/'/g, "''")}'`;
		} catch {
			return `'${String(value).replace(/'/g, "''")}'`;
		}
	}
	return `'${String(value).replace(/'/g, "''")}'`;
}

export function formatRowsAsInsertSQL(
	tableName: string,
	columns: string[],
	rows: Record<string, unknown>[],
	driver = 'postgres'
): string {
	const safeTable = tableName.trim() || 'table_name';
	const safeColumns = columns.filter((col) => col && !col.startsWith('_'));
	if (safeColumns.length === 0 || rows.length === 0) return '';

	const quotedTable = quoteSqlIdentifier(safeTable, driver);
	const quotedColumns = safeColumns.map((col) => quoteSqlIdentifier(col, driver)).join(', ');

	return rows
		.map((row) => {
			const values = safeColumns.map((col) => formatSqlLiteral(row[col])).join(', ');
			return `INSERT INTO ${quotedTable} (${quotedColumns}) VALUES (${values});`;
		})
		.join('\n');
}

export function formatValuesAsSqlInClause(values: unknown[]): string {
	const seen = new Set<string>();
	const literals: string[] = [];
	for (const value of values) {
		if (value === null || value === undefined) continue;
		const literal = formatSqlLiteral(value);
		if (!seen.has(literal)) {
			seen.add(literal);
			literals.push(literal);
		}
	}
	if (literals.length === 0) return '()';
	return `(${literals.join(', ')})`;
}

function formatCellForTextTable(value: unknown): string {
	if (value === null || value === undefined) return 'NULL';
	if (typeof value === 'object') {
		try {
			return JSON.stringify(value);
		} catch {
			return String(value);
		}
	}
	return String(value);
}

export function formatRowsAsMarkdown(columns: string[], rows: Record<string, unknown>[]): string {
	const safeColumns = columns.filter((col) => col && !col.startsWith('_'));
	if (safeColumns.length === 0) return '';

	const escapeMd = (text: string) => text.replace(/\|/g, '\\|').replace(/\r?\n/g, '<br>');

	const header = `| ${safeColumns.map(escapeMd).join(' | ')} |`;
	const separator = `| ${safeColumns.map(() => '---').join(' | ')} |`;
	const body = rows.map(
		(row) =>
			`| ${safeColumns.map((col) => escapeMd(formatCellForTextTable(row[col]))).join(' | ')} |`
	);

	return [header, separator, ...body].join('\n');
}

export function formatRowsAsTsv(columns: string[], rows: Record<string, unknown>[]): string {
	const safeColumns = columns.filter((col) => col && !col.startsWith('_'));
	if (safeColumns.length === 0) return '';

	const clean = (text: string) => text.replace(/\t/g, ' ').replace(/\r?\n/g, ' ');
	const header = safeColumns.map(clean).join('\t');
	const body = rows.map((row) =>
		safeColumns.map((col) => clean(formatCellForTextTable(row[col]))).join('\t')
	);

	return [header, ...body].join('\n');
}

export interface JsonInspection {
	isJson: boolean;
	formatted: string;
	compact: string;
}

export function inspectJsonValue(value: unknown): JsonInspection {
	if (value === null || value === undefined) {
		return { isJson: false, formatted: 'NULL', compact: 'NULL' };
	}
	if (typeof value === 'object') {
		try {
			return {
				isJson: true,
				formatted: JSON.stringify(value, null, 2),
				compact: JSON.stringify(value)
			};
		} catch {
			const fallback = String(value);
			return { isJson: false, formatted: fallback, compact: fallback };
		}
	}
	if (typeof value === 'string') {
		const trimmed = value.trim();
		if (
			(trimmed.startsWith('{') && trimmed.endsWith('}')) ||
			(trimmed.startsWith('[') && trimmed.endsWith(']'))
		) {
			try {
				const parsed = JSON.parse(trimmed);
				if (parsed !== null && typeof parsed === 'object') {
					return {
						isJson: true,
						formatted: JSON.stringify(parsed, null, 2),
						compact: JSON.stringify(parsed)
					};
				}
			} catch {
				// Not valid JSON; treat as plain string.
			}
		}
		return { isJson: false, formatted: value, compact: value };
	}
	const text = String(value);
	return { isJson: false, formatted: text, compact: text };
}
