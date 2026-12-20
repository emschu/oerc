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
  // Mirrors the server default search range: the last 24 hours up to the configured
  // SearchDaysInFuture horizon (5 days by default, at 03:00 local time).
  private readonly initialRange: [Date, Date] = [
    dayjs().subtract(24, 'hour').toDate(),
    dayjs().add(6, 'day').hour(3).minute(0).second(0).millisecond(0).toDate()
  ];

  constructor() {
    super();
    effect(() => {
      const status = this.apiService.status();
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
      defaultDate: this.initialRange,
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
        this.rangeError = '';
        this.setPickerDates(from, to);
        this.runSearch(searchKey, from, to);
      } else {
        if (from || to) {
          this.rangeError = 'Invalid time range, using the initial search range.';
        } else {
          this.rangeError = '';
        }
        // No range in the URL: use the dates the picker starts with.
        const [initialFrom, initialTo] = this.initialRange;
        this.setPickerDates(initialFrom.toISOString(), initialTo.toISOString());
        this.runSearch(searchKey, initialFrom.toISOString(), initialTo.toISOString());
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
    this.searchSubscription = this.apiService.search(searchKey, from, to).subscribe({
      next: value => {
        this.isInErrors = false;
        this.programEntryList = value ?? [];
        this.finishLoading();
      },
      error: err => {
        this.isInErrors = true;
        console.error(err);
        this.programEntryList = [];
        this.finishLoading();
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
