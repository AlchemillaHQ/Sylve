/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { CatalogTemplate, CatalogVariable } from '$lib/types/container/catalog';
import type { Suggestion } from './create';

export type Settings = {
	variant: string;
	values: Record<string, string>;
	choices: Record<string, string>;
	stack: string;
};

const NAME = /^[A-Za-z0-9][A-Za-z0-9-]{0,62}$/;

export function initialSettings(template: CatalogTemplate, stacks: Set<string>): Settings {
	const asks = template.choices.flatMap((choice) => choice.options.flatMap((option) => option.ask));
	let stack = template.stack;
	if (stack) {
		for (let copy = 2; stacks.has(stack); copy++) stack = `${template.stack}-${copy}`;
	}
	return {
		variant: template.app.variants.find((variant) => variant.default)?.id ?? '',
		values: Object.fromEntries(
			[...asks, ...template.variables].map((variable) => [variable.name, variable.default])
		),
		choices: Object.fromEntries(template.choices.map((choice) => [choice.id, choice.default])),
		stack
	};
}

function chosenOptions(template: CatalogTemplate, settings: Settings) {
	return template.choices.flatMap((choice) =>
		choice.options.filter((option) => option.id === settings.choices[choice.id])
	);
}

export function askedVariables(template: CatalogTemplate, settings: Settings): CatalogVariable[] {
	return chosenOptions(template, settings)
		.flatMap((option) => option.ask)
		.filter((variable) => !template.variables.some((other) => other.name === variable.name));
}

export function stackMembers(template: CatalogTemplate, settings: Settings): string[] {
	const chosen = chosenOptions(template, settings);
	const drops = new Set(chosen.flatMap((option) => option.drops));
	const base = template.stack;
	const named = (name: string) => {
		if (!base || !settings.stack) return name;
		if (name === base) return settings.stack;
		return name.startsWith(`${base}-`) ? settings.stack + name.slice(base.length) : name;
	};
	return [
		...template.containers.filter((name) => !drops.has(name)),
		...chosen.flatMap((option) => option.adds)
	].map(named);
}

export function generated(variable: CatalogVariable): boolean {
	return variable.type === 'secret' && !variable.optional;
}

export function required(variable: CatalogVariable): boolean {
	return !variable.optional && !variable.target && !variable.folders.length && !generated(variable);
}

export function settingProblems(
	template: CatalogTemplate,
	settings: Settings
): Record<string, string> {
	const issues: Record<string, string> = {};
	if (template.stack && settings.stack.trim() && !NAME.test(settings.stack.trim())) {
		issues.__stack = 'Letters, digits and hyphens';
	}
	for (const variable of [...template.variables, ...askedVariables(template, settings)]) {
		const value = String(settings.values[variable.name] ?? '').trim();
		if (required(variable) && !value) issues[variable.name] = 'Required';
		else if (variable.type === 'port' && value) {
			const port = Number(value);
			if (!Number.isInteger(port) || port < 1 || port > 65535) {
				issues[variable.name] = 'A port from 1 to 65535';
			}
		}
	}
	return issues;
}

export function suggestionsOf(template: CatalogTemplate | null): Suggestion[] {
	return (template?.variables ?? [])
		.filter((variable) => variable.target)
		.map((variable) => ({
			label: variable.label || variable.name,
			target: variable.target,
			volume: variable.volume,
			owner: variable.owner
		}));
}
