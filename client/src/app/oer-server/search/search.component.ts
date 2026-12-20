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
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  effect,
  ElementRef,
  HostListener,
  inject,
  OnDestroy,
  OnInit,
  ViewChild
} from '@angular/core';
import {HttpErrorResponse} from '@angular/common/http';
import {ActivatedRoute, Router} from '@angular/router';
import {ApiService} from '../api.service';
import {ProgramEntry} from '../entities';
import {AbstractReadMoreComponent} from '../AbstractReadMoreComponent';
import {SearchService} from './search.service';
import {Subscription} from 'rxjs';
import {AppDatePipe} from '../../util/app-date.pipe';
import {ReadMorePipe} from '../read-more.pipe';
import {SearchPipe} from '../search.pipe';
import {SpinnerComponent} from '../../util/spinner/spinner.component';
import flatpickr from 'flatpickr';
import * as flatPickrLang from 'flatpickr/dist/l10n/de';
import dayjs from 'dayjs';
import {environment} from '../../../environments/environment';

type FlatPickrInstance = flatpickr.Instance;

/** Matches searchMaxTimeRangeDays in the server's search handler. */
const MAX_SEARCH_RANGE_DAYS = 21;

@Component({
  selector: 'app-search',
  templateUrl: './search.component.html',
  styleUrls: ['./search.component.scss'],
  changeDetection: ChangeDetectionStrategy.Eager,
  standalone: true,
  imports: [
    AppDatePipe,
    ReadMorePipe,
    SearchPipe,
    SpinnerComponent
  ]
})
export class SearchComponent extends AbstractReadMoreComponent implements OnInit, AfterViewInit, OnDestroy {
  programEntryList: ProgramEntry[] = [];
  searchString = '';
  isSearchInProgressIndicator = false;
  isInErrors = false;
  rangeError = '';

  @ViewChild('dateRangePicker') dateRangePickerElement?: ElementRef<HTMLInputElement>;

  public apiService = inject(ApiService);
  private activeRoute = inject(ActivatedRoute);
  private router = inject(Router);
  private searchService = inject(SearchService);

  private routeSubscription: Subscription | null = null;
  private searchSubscription: Subscription | null = null;
  private dateTimePickrInstance?: FlatPickrInstance;
  private pendingRange: [string, string] | null = null;

  private readonly datePickerFormat = 'DD.MM.YY HH:mm';
  // True while the server applies its default range (no range in the URL).
  private usingDefaultRange = false;
  private defaultRangeDays: number | null = null;

  /**
   * Mirrors the server default search range: the last 24 hours up to the configured
   * SearchDaysInFuture horizon (03:00 of the following day). The horizon is taken from
   * the status response, 5 days (the shipped default) are assumed until it is loaded.
   */
  private defaultRange(): [Date, Date] {
    const days = this.apiService.status()?.search_days_in_future ?? 5;
    this.defaultRangeDays = days;
    return [
      dayjs().subtract(24, 'hour').toDate(),
      dayjs().add(days + 1, 'day').hour(3).minute(0).second(0).millisecond(0).toDate()
    ];
  }

  constructor() {
    super();
    effect(() => {
      const status = this.apiService.status();
      if (this.usingDefaultRange && status && status.search_days_in_future !== this.defaultRangeDays) {
        // the status arrived after the page was opened: show the real default range
        const [defaultFrom, defaultTo] = this.defaultRange();
        this.setPickerDates(defaultFrom.toISOString(), defaultTo.toISOString());
      }
      if (status?.data_start_time && status?.data_end_time) {
        this.dateTimePickrInstance?.set({
          minDate: dayjs(status.data_start_time).format(),
          maxDate: dayjs(status.data_end_time).format()
        });
      }
    });
  }

  ngOnInit(): void {
    this.initSearch();
  }

  ngAfterViewInit(): void {
    if (!this.dateRangePickerElement) {
      return;
    }
    this.dateTimePickrInstance = flatpickr(this.dateRangePickerElement.nativeElement, {
      locale: flatPickrLang.German,
      enableTime: true,
      allowInput: false,
      time_24hr: true,
      clickOpens: true,
      dateFormat: this.datePickerFormat,
      altFormat: this.datePickerFormat,
      defaultHour: 0,
      minuteIncrement: 15,
      enableSeconds: false,
      mode: 'range',
      defaultDate: this.defaultRange(),
      onChange: (selectedDates: Date[]) => this.onDateRangeChange(selectedDates),
      parseDate: (dateString: string) => {
        const parts = /^(\d{1,2})\.(\d{1,2})\.(\d{2,4})\s+(\d{1,2}):(\d{2})$/.exec(dateString.trim());
        if (!parts) {
          return new Date(NaN);
        }
        const year = parts[3].length === 2 ? 2000 + Number(parts[3]) : Number(parts[3]);
        return new Date(year, Number(parts[2]) - 1, Number(parts[1]), Number(parts[4]), Number(parts[5]));
      },
      formatDate: (date: Date, format: string) => dayjs(date).locale(environment.locale).format(format)
    }) as FlatPickrInstance;

    this.applyStatusBounds();
    if (this.pendingRange) {
      this.setPickerDates(this.pendingRange[0], this.pendingRange[1]);
      this.pendingRange = null;
    }
  }

  private applyStatusBounds(): void {
    const status = this.apiService.status();
    if (status?.data_start_time && status?.data_end_time) {
      this.dateTimePickrInstance?.set({
        minDate: dayjs(status.data_start_time).format(),
        maxDate: dayjs(status.data_end_time).format()
      });
    }
  }

  private initSearch(): void {
    this.routeSubscription = this.activeRoute.queryParamMap.subscribe(params => {
      const searchKey = params.get('query') ?? '';
      this.searchString = searchKey;
      this.searchService.lastSearchStringSubject.set(searchKey);

      const from = params.get('from');
      const to = params.get('to');
      if (from && to && this.isValidRange(new Date(from), new Date(to))) {
        this.usingDefaultRange = false;
        this.rangeError = '';
        this.setPickerDates(from, to);
        this.runSearch(searchKey, from, to);
      } else {
        this.rangeError = (from || to) ? 'Invalid time range, using the default search range.' : '';
        // No (valid) range in the URL: let the server apply its default range and show it
        // in the picker.
        this.usingDefaultRange = true;
        const [defaultFrom, defaultTo] = this.defaultRange();
        this.setPickerDates(defaultFrom.toISOString(), defaultTo.toISOString());
        this.runSearch(searchKey, null, null);
      }
    });
  }

  private setPickerDates(from: string, to: string): void {
    if (!this.dateTimePickrInstance) {
      this.pendingRange = [from, to];
      return;
    }
    this.dateTimePickrInstance.setDate([new Date(from), new Date(to)], false);
  }

  private isValidRange(from: Date, to: Date): boolean {
    if (isNaN(from.getTime()) || isNaN(to.getTime()) || !to.getTime() || to <= from) {
      return false;
    }
    // AddDate is used on the server, so subtract an hour to stay valid across DST changes.
    const maxTo = dayjs(from).add(MAX_SEARCH_RANGE_DAYS, 'day').subtract(1, 'hour');
    return !dayjs(to).isAfter(maxTo);
  }

  private runSearch(searchKey: string, from: string | null, to: string | null): void {
    this.searchSubscription?.unsubscribe();
    this.isSearchInProgressIndicator = true;
    this.apiService.isLoadingSubject.set(true);
    let received = false;
    this.searchSubscription = this.apiService.search(searchKey, from, to).subscribe({
      next: value => {
        received = true;
        this.isInErrors = false;
        this.programEntryList = value ?? [];
        this.finishLoading();
      },
      error: err => {
        received = true;
        this.isInErrors = true;
        console.error(err);
        const serverMessage = err instanceof HttpErrorResponse ? err.error?.message : null;
        this.rangeError = typeof serverMessage === 'string' ? serverMessage : this.rangeError;
        this.programEntryList = [];
        this.finishLoading();
      },
      complete: () => {
        // The API service completes without a value if the API is unavailable (or a
        // request failed with a server error): do not keep the loading state forever.
        if (!received) {
          this.isInErrors = true;
          this.programEntryList = [];
          this.finishLoading();
        }
      }
    });
  }

  private finishLoading(): void {
    this.isSearchInProgressIndicator = false;
    setTimeout(() => this.apiService.isLoadingSubject.set(false), 300);
  }

  /**
   * Called when the user picks two boundaries. Ship them as RFC3339 query parameters
   * so the URL stays shareable and the server applies its time range search.
   */
  onDateRangeChange(selectedDates: Date[]): void {
    if (selectedDates.length < 2) {
      return;
    }
    const from = dayjs(selectedDates[0]);
    let to = dayjs(selectedDates[1]);
    if (!to.isAfter(from)) {
      this.rangeError = 'The end of the time range must be after its start.';
      return;
    }

    const maxTo = from.add(MAX_SEARCH_RANGE_DAYS, 'day').subtract(1, 'hour');
    if (to.isAfter(maxTo)) {
      to = maxTo;
      this.rangeError = `The time range is limited to ${MAX_SEARCH_RANGE_DAYS} days.`;
      this.dateTimePickrInstance?.setDate([from.toDate(), to.toDate()], false);
    } else {
      this.rangeError = '';
    }
    this.navigateToRange(from.toISOString(), to.toISOString());
  }

  private navigateToRange(from: string | null, to: string | null): void {
    void this.router.navigate([], {
      relativeTo: this.activeRoute,
      queryParams: {query: this.searchString, from, to},
      queryParamsHandling: 'merge',
      replaceUrl: true
    });
  }

  ngOnDestroy(): void {
    this.routeSubscription?.unsubscribe();
    this.searchSubscription?.unsubscribe();
    this.dateTimePickrInstance?.destroy();
  }

  @HostListener('click', ['$event'])
  onClick(e: Event): void {
    if ((e.target as Element | null)?.closest?.('.read-more, .read-less')) {
      this.onReadMore(e);
    }
  }
}
