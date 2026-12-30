<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import type { Draft, Field } from '../Create/create';

	let {
		id,
		draft = $bindable(),
		hostAdmin,
		disabled = false,
		problem,
		touch
	}: {
		id: string;
		draft: Draft;
		hostAdmin: boolean;
		disabled?: boolean;
		problem: (field: Field) => string;
		touch: (field: Field) => void;
	} = $props();

	let blocked = $derived(
		hostAdmin || draft.devfsRuleset.trim() ? '' : 'Only node admins can set custom devfs rules'
	);
</script>

<FieldBlock
	id="{id}-devfsRuleset"
	label="Custom Devfs Ruleset"
	help="Devfs rules added to the container’s /dev ruleset, such as unhiding GPU devices. Leave it empty for the default container ruleset."
	error={problem('devfsRuleset')}
>
	<Textarea
		id="{id}-devfsRuleset"
		value={draft.devfsRuleset}
		placeholder={blocked || "add path 'dri' unhide\nadd path 'dri/*' unhide"}
		rows={8}
		class="font-mono text-xs {blocked ? 'placeholder:font-sans' : ''}"
		disabled={disabled || Boolean(blocked)}
		oninput={(event) => (draft.devfsRuleset = event.currentTarget.value)}
		onblur={() => touch('devfsRuleset')}
		aria-invalid={problem('devfsRuleset') ? true : undefined}
	/>
</FieldBlock>
