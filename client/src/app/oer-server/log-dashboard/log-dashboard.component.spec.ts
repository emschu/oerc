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
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ApiService } from '../api.service';
import { of, BehaviorSubject } from 'rxjs';

import { LogDashboardComponent } from './log-dashboard.component';

describe('LogdashboardComponent', () => {
  let component: LogDashboardComponent;
  let fixture: ComponentFixture<LogDashboardComponent>;
  let apiServiceMock: any;

  beforeEach(async () => {
    apiServiceMock = {
      updateStatus: jasmine.createSpy('updateStatus'),
      logEntries: jasmine.createSpy('logEntries').and.returnValue(of({
        elements: [], size: 0, page: 0, page_count: 0, page_size: 250, entry_count: 0
      })),
      statusSubject: new BehaviorSubject<any>(null),
      isWindowOpenedSubject: new BehaviorSubject<boolean>(true)
    };

    await TestBed.configureTestingModule({
      declarations: [ LogDashboardComponent ],
      providers: [
        { provide: ApiService, useValue: apiServiceMock }
      ]
    })
    .compileComponents();
  });

  beforeEach(() => {
    fixture = TestBed.createComponent(LogDashboardComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('should pass combined filters and reset pagination when applying filters', () => {
    component.currentPage = 3;
    component.filters = {level: 'error', component: 'fetch', source: 'ARD', fetch_run_id: 'run-1'};
    component.applyFilters();
    expect(apiServiceMock.logEntries).toHaveBeenCalledWith(0, {
      level: 'error', component: 'fetch', source: 'ARD', fetch_run_id: 'run-1'
    });
  });

  it('should clear filters when requested', () => {
    component.filters = {level: 'warn', component: 'search', source: 'ZDF', fetch_run_id: 'run-2'};
    component.clearFilters();
    expect(apiServiceMock.logEntries).toHaveBeenCalledWith(0, {
      level: '', component: '', source: '', fetch_run_id: ''
    });
  });
});
