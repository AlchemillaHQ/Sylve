<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Input } from '$lib/components/ui/input/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import type { Draft, Field } from '../Create/create';

	let {
		id,
		draft = $bindable(),
		disabled = false,
		problem,
		touch
	}: {
		id: string;
		draft: Draft;
		disabled?: boolean;
		problem: (field: Field) => string;
		touch: (field: Field) => void;
	} = $props();
</script>

{#snippet area(
	field: Field | null,
	key: 'command' | 'entrypoint',
	label: string,
	help: string,
	placeholder: string
)}
	<FieldBlock id="{id}-{key}" {label} {help} error={field ? problem(field) : ''}>
		<Textarea
			id="{id}-{key}"
			value={draft[key]}
			{placeholder}
			rows={3}
			class="font-mono text-xs"
			{disabled}
			oninput={(event) => (draft[key] = event.currentTarget.value)}
			onblur={() => field && touch(field)}
			aria-invalid={field && problem(field) ? true : undefined}
		/>
	</FieldBlock>
{/snippet}

{#snippet text(
	field: Field | null,
	key: 'workDir' | 'user' | 'shmSize',
	label: string,
	help: string,
	placeholder: string
)}
	<FieldBlock id="{id}-{key}" {label} {help} error={field ? problem(field) : ''}>
		<Input
			id="{id}-{key}"
			value={draft[key]}
			{placeholder}
			autocomplete="off"
			spellcheck={false}
			class="font-mono"
			{disabled}
			oninput={(event) => (draft[key] = event.currentTarget.value)}
			onblur={() => field && touch(field)}
			aria-invalid={field && problem(field) ? true : undefined}
		/>
	</FieldBlock>
{/snippet}

<div class="grid gap-4">
	<div class="grid gap-4 sm:grid-cols-2">
		{@render area(
			null,
			'command',
			'Command',
			'Replaces the image’s command, one argument per line. Leave it empty to use the image’s own.',
			'/usr/local/bin/redis-server\n--appendonly\nyes'
		)}
		{@render area(
			null,
			'entrypoint',
			'Entrypoint',
			'Replaces the image’s entrypoint, one argument per line. Leave it empty to use the image’s own.',
			'/bin/sh\n-c'
		)}
	</div>
	<div class="grid gap-4 sm:grid-cols-3">
		{@render text(
			'workDir',
			'workDir',
			'Working Directory',
			'The directory the command runs in, as an absolute path. Leave it empty to use the image’s own.',
			'/srv/app'
		)}
		{@render text(
			null,
			'user',
			'User',
			'The user, or UID[:GID], the command runs as. Leave it empty to use the image’s own.',
			'1000:1000'
		)}
		{@render text(
			'shmSize',
			'shmSize',
			'Shared Memory Size',
			'The size of /dev/shm, mostly needed by Linux apps. Leave it empty for Podman’s default.',
			'64m'
		)}
	</div>
</div>
