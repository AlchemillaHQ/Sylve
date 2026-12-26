<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { updateKerberosSettings } from '$lib/api/directory-services';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { KerberosSettings } from '$lib/types/directory-services';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { errorOf } from '../ActiveDirectory/ad';
	import { APP_KEYS, defaultsProblem, LIB_KEYS, rawError, readable } from './kerberos';

	let {
		hostname,
		settings,
		kind,
		onClose,
		onSaved
	}: {
		hostname: string;
		settings: KerberosSettings;
		kind: 'lib' | 'app';
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const saved = untrack(() => settings);
	const app = untrack(() => kind) === 'app';
	const label = app ? 'Application Defaults' : 'Library Defaults';

	let text = $state(app ? saved.appDefaults : saved.libDefaults);
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let serverError = $state<{ message: string; value: string } | null>(null);
	let closed = false;

	let issue = $derived(defaultsProblem(text, app));

	onDestroy(() => (closed = true));

	function problem(): string {
		if (serverError && serverError.value === text) return serverError.message;
		if (typing(`${id}-text`)) return '';
		return attempted || touched ? issue : '';
	}

	function placeError(raw: string): string {
		const unsupported = /^unsupported Kerberos default: (.+)$/.exec(raw)?.[1];
		if (unsupported) return `${unsupported} isn’t supported`;
		const invalid = /^invalid value for Kerberos default (.+)$/.exec(raw)?.[1];
		if (invalid) return `${invalid} has an invalid value`;
		if (raw === 'expected key = value in Kerberos defaults') return 'Use key = value lines';
		if (raw === 'keep comments in Kerberos defaults on their own line') {
			return 'Put comments on their own line';
		}
		if (raw === 'unbalanced Kerberos defaults') return 'A { or } has no match';
		if (raw === 'blocks are only supported for application defaults') {
			return 'Blocks only work in application defaults';
		}
		return '';
	}

	async function save() {
		attempted = true;
		if (saving || issue) return;
		saving = true;
		error = '';
		try {
			const result = await updateKerberosSettings(
				app
					? { appDefaults: text, libDefaults: saved.libDefaults }
					: { appDefaults: saved.appDefaults, libDefaults: text },
				{ hostname: host }
			);
			if (closed) return;
			if (result.status === 'error') {
				const message = placeError(rawError(result));
				if (message) serverError = { message, value: text };
				else error = readable(result);
				return;
			}
			toast.success(`Saved the ${label.toLowerCase()}`, { position: 'bottom-center' });
			onSaved();
			onClose();
		} catch (cause) {
			if (!closed) error = errorOf(cause);
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Edit {label}"
	icon={app ? 'icon-[lucide--app-window]' : 'icon-[lucide--library]'}
	description={app
		? 'Settings for particular Kerberos programs. They apply to new tickets.'
		: 'Settings for every Kerberos program on this node. They replace Sylve’s defaults and apply to new tickets.'}
	size="sm:max-w-2xl"
	{saving}
	changed={!(attempted && issue)}
	{error}
	onSubmit={() => void save()}
	{onClose}
>
	<FieldBlock
		id="{id}-text"
		{label}
		help={app
			? `key = value lines, or a block such as pam = { … } for one program. Supported: ${APP_KEYS.join(', ')}.`
			: `One key = value per line. Supported: ${LIB_KEYS.join(', ')}.`}
		error={problem()}
	>
		<Textarea
			id="{id}-text"
			bind:value={text}
			placeholder={app
				? 'pam = {\n  forwardable = true\n}'
				: 'ticket_lifetime = 10h\nclockskew = 300'}
			rows={12}
			spellcheck="false"
			autocomplete="off"
			class="max-h-[50vh] font-mono text-xs"
			disabled={saving}
			onblur={() => (touched = true)}
			aria-invalid={problem() ? true : undefined}
		/>
	</FieldBlock>
</EditDialog>
