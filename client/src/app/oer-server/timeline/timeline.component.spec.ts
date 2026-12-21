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
import {ComponentFixture, TestBed, waitForAsync} from '@angular/core/testing';


import {signal} from '@angular/core';
import {FormsModule} from '@angular/forms';
import {ApiService} from '../api.service';
import {of} from 'rxjs';

import {TimelineComponent} from './timeline.component';

describe('TimelineComponent', () => {
  let component: TimelineComponent;
  let fixture: ComponentFixture<TimelineComponent>;
  let apiServiceMock: any;

  beforeEach(waitForAsync(() => {
    apiServiceMock = {
      fetchProgramForDay: jasmine.createSpy('fetchProgramForDay'),
      statusSubject: signal<any>(null),
      channelsSignal: signal<any>(null),
      programSubject: signal<any>(null),
      isLoadingSubject: signal<boolean>(false),
      entry: jasmine.createSpy('entry').and.returnValue(of(null)),
      getChannelById: jasmine.createSpy('getChannelById').and.returnValue(null)
    };

    TestBed.configureTestingModule({
      imports: [TimelineComponent, FormsModule],
      providers: [
        {provide: ApiService, useValue: apiServiceMock}
      ]
    })
      .compileComponents();
  }));

  beforeEach(() => {
    fixture = TestBed.createComponent(TimelineComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });
});
