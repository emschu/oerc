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
import {TestBed} from '@angular/core/testing';
import {HttpClientTestingModule, HttpTestingController} from '@angular/common/http/testing';

import {ApiService} from './api.service';

describe('ApiService', () => {
  let service: ApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [HttpClientTestingModule],
      providers: [ApiService]
    });
    service = TestBed.inject(ApiService);
    httpMock = TestBed.inject(HttpTestingController);

    // Flush the requests issued by the service constructor.
    httpMock.expectOne(req => req.url.endsWith('/ping')).flush({data: 'Pong'});
    httpMock.expectOne(req => req.url.endsWith('/channels')).flush({data: [], size: 0});
    httpMock.expectOne(req => req.url.endsWith('/status')).flush({});
    httpMock.expectOne(req => req.url.endsWith('/tv-shows')).flush([]);
  });

  afterEach(() => httpMock.verify());

  it('should be created', () => {
    expect(service).toBeTruthy();
  });

  it('should send the time range with a search request', () => {
    service.search('news', '2026-12-01T00:00:00.000Z', '2026-12-05T00:00:00.000Z').subscribe();

    const request = httpMock.expectOne(req => req.url.endsWith('/search'));
    expect(request.request.params.get('query')).toBe('news');
    expect(request.request.params.get('from')).toBe('2026-12-01T00:00:00.000Z');
    expect(request.request.params.get('to')).toBe('2026-12-05T00:00:00.000Z');
    request.flush([]);
  });

  it('should omit the time range when none was selected', () => {
    service.search('news').subscribe();

    const request = httpMock.expectOne(req => req.url.endsWith('/search'));
    expect(request.request.params.get('query')).toBe('news');
    expect(request.request.params.has('from')).toBeFalse();
    expect(request.request.params.has('to')).toBeFalse();
    request.flush([]);
  });
});
