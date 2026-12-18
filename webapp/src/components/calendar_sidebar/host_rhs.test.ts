import {legacy_createStore as createStore} from 'redux';
import type {UnknownAction} from 'redux';

import {expandRHS, rhsExpanded} from './host_rhs';

test('uses the RHS contract checked in Mattermost 11.7.0 and 12.1.0', () => {
    const store = createStore((state = {views: {rhs: {isSidebarExpanded: false}}}, action: UnknownAction) => (action.type === 'SET_RHS_EXPANDED' ? {views: {rhs: {isSidebarExpanded: action.expanded}}} : state));
    const dispatch = jest.spyOn(store, 'dispatch');
    expect(rhsExpanded(store.getState())).toBe(false);
    expect(expandRHS(store)).toBe(true);
    expect(dispatch).toHaveBeenCalledWith({type: 'SET_RHS_EXPANDED', expanded: true});
});

test.each([null, {}, {views: {}}, {views: {rhs: null}}, {views: {rhs: {isSidebarExpanded: 'true'}}}])('does not dispatch against an unknown shape: %j', (state) => {
    const store = {getState: () => state, dispatch: jest.fn()};
    expect(rhsExpanded(state)).toBeUndefined();
    expect(expandRHS(store)).toBe(false);
    expect(store.dispatch).not.toHaveBeenCalled();
});

test('reports an unrecognized action without claiming expansion', () => {
    const store = {getState: () => ({views: {rhs: {isSidebarExpanded: false}}}), dispatch: jest.fn()};
    expect(expandRHS(store)).toBe(false);
});
