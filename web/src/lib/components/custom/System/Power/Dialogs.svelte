<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { beforeNavigate } from '$app/navigation';
	import {
		dismissPowerDialogs,
		powerDialogs,
		restorePowerOperation
	} from '$lib/stores/power.svelte';
	import { onMount } from 'svelte';
	import Confirm from './Confirm.svelte';
	import Operation from './Operation.svelte';

	onMount(restorePowerOperation);
	beforeNavigate(dismissPowerDialogs);
</script>

{#if powerDialogs.confirm}
	{#key powerDialogs.confirm}
		<Confirm node={powerDialogs.confirm.node} action={powerDialogs.confirm.action} />
	{/key}
{/if}
{#if powerDialogs.operation}
	{#key powerDialogs.operation}
		<Operation node={powerDialogs.operation.node} id={powerDialogs.operation.id} />
	{/key}
{/if}
