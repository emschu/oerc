/*
 * oerc, alias oer-collector
 * Copyright (C) 2021-2026 emschu[aet]mailbox.org
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as
 * published by the Free Software Foundation, either version 3 of the
 * License, or (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public
 * License along with this program.
 * If not, see <https://www.gnu.org/licenses/>.
 */
import {signal} from '@angular/core';
import {ComponentFixture, TestBed} from '@angular/core/testing';
import {ActivatedRoute, ParamMap, Router, convertToParamMap} from '@angular/router';
import {BehaviorSubject, of} from 'rxjs';

import {ApiService} from '../api.service';
import {SearchComponent} from './search.component';

describe('SearchComponent', () => {
  let component: SearchComponent;
  let fixture: ComponentFixture<SearchComponent>;
  let apiServiceMock: any;
  let routerMock: any;
  let paramsSubject: BehaviorSubject<ParamMap>;

  const from = '2026-12-01T00:00:00.000Z';
  const to = '2026-12-05T00:00:00.000Z';

  beforeEach(async () => {
    paramsSubject = new BehaviorSubject<ParamMap>(convertToParamMap({query: 'news'}));
    apiServiceMock = {
      status: signal(null),
      isLoadingSubject: signal(false),
      search: jasmine.createSpy('search').and.returnValue(of([]))
    };
    routerMock = {
      navigate: jasmine.createSpy('navigate').and.returnValue(Promise.resolve(true))
    };
    const routeMock = {
      queryParamMap: paramsSubject,
      get snapshot() {
        return {queryParamMap: paramsSubject.value};
      }
    };

    await TestBed.configureTestingModule({
      imports: [SearchComponent],
      providers: [
        {provide: ApiService, useValue: apiServiceMock},
        {provide: ActivatedRoute, useValue: routeMock},
        {provide: Router, useValue: routerMock}
      ]
    }).compileComponents();

    fixture = TestBed.createComponent(SearchComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('should use the picker initial range when no range is given', () => {
    const [initialFrom, initialTo] = component['initialRange'];
    expect(apiServiceMock.search).toHaveBeenCalledWith('news', initialFrom.toISOString(), initialTo.toISOString());
  });

  it('should pass the time range from the url to the search api', () => {
    paramsSubject.next(convertToParamMap({query: 'news', from, to}));

    expect(apiServiceMock.search).toHaveBeenCalledWith('news', from, to);
  });

  it('should ignore an invalid time range', () => {
    paramsSubject.next(convertToParamMap({query: 'news', from, to: '2027-01-01T00:00:00.000Z'}));

    const [initialFrom, initialTo] = component['initialRange'];
    expect(apiServiceMock.search).toHaveBeenCalledWith('news', initialFrom.toISOString(), initialTo.toISOString());
    expect(component.rangeError).toBeTruthy();
  });

  it('should write a picked range to the url', () => {
    component.onDateRangeChange([new Date(from), new Date(to)]);

    expect(routerMock.navigate).toHaveBeenCalledWith([], jasmine.objectContaining({
      queryParams: {query: 'news', from, to}
    }));
  });
});
