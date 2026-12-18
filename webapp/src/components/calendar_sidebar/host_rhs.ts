import type {Store} from 'redux';

// Private host contract, verified in Mattermost v11.7.0 and v12.1.0:
// utils/constants.tsx, actions/views/rhs.ts, reducers/views/rhs.ts,
// selectors/rhs.ts. Keep all access here; never guess at a changed shape.
export function rhsExpanded(state: unknown): boolean | undefined {
    const rhs = (state as {views?: {rhs?: {isSidebarExpanded?: unknown}}} | null)?.views?.rhs;
    return typeof rhs?.isSidebarExpanded === 'boolean' ? rhs.isSidebarExpanded : undefined;
}

export function expandRHS(store: Pick<Store, 'getState' | 'dispatch'>): boolean {
    if (rhsExpanded(store.getState()) === undefined) {
        return false;
    }
    store.dispatch({type: 'SET_RHS_EXPANDED', expanded: true});
    return rhsExpanded(store.getState()) === true;
}
