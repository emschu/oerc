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
import {ChangeDetectionStrategy, Component, inject, OnDestroy, OnInit} from '@angular/core';
import {ApiService} from '../api.service';
import {LogEntry, LogEntryResponse, LogFilters} from '../entities';
import {Subscription} from 'rxjs';
import {NavigationEnd, Router} from '@angular/router';
import {filter} from 'rxjs/operators';
import {AppDatePipe} from '../../util/app-date.pipe';
import {FormsModule} from '@angular/forms';

@Component({
  selector: 'app-logdashboard',
  templateUrl: './log-dashboard.component.html',
  styleUrls: ['./log-dashboard.component.scss'],
  changeDetection: ChangeDetectionStrategy.Eager,
  standalone: true,
  imports: [
    AppDatePipe,
    FormsModule
  ]
})
export class LogDashboardComponent implements OnInit, OnDestroy {
  logEntries: LogEntryResponse | null = null;
  public currentPage = 1;
  public totalPages = 0;
  public totalEntryCount = 0;
  public filters: LogFilters = {level: '', component: '', source: '', fetch_run_id: ''};
  public readonly levels = ['info', 'warn', 'error'];
  public readonly components = ['fetch', 'overlap', 'search'];
  public readonly sources = ['ARD', 'ZDF', 'ORF', 'SRF'];

  private apiService = inject(ApiService);
  private router = inject(Router);

  private logEntrySubscription: Subscription | null = null;
  private routerEventsSubscription: Subscription | null = null;

  constructor() {
  }

  ngOnInit(): void {
    this.routerEventsSubscription = this.router.events.pipe(
      filter(event => event instanceof NavigationEnd)
    ).subscribe((event: any) => {
      const navigationEndEvent = event as NavigationEnd;
      if (navigationEndEvent.urlAfterRedirects === '/log') {
        this.currentPage = 1;
        this.loadLog();
      }
    });
    this.loadLog();
  }

  public goToNextPage(): void {
    this.currentPage++;
    this.loadLog();
  }

  public goToPreviousPage(): void {
    if (this.currentPage > 1) {
      this.currentPage--;
      this.loadLog();
    }
  }

  public goToPage(page: number): void {
    this.currentPage = page;
    this.loadLog();
  }

  public applyFilters(): void {
    this.currentPage = 1;
    this.loadLog();
  }

  public clearFilters(): void {
    this.filters = {level: '', component: '', source: '', fetch_run_id: ''};
    this.applyFilters();
  }

  public levelLabel(entry: LogEntry): string {
    return entry.level || 'legacy';
  }

  public displayValue(value: string): string {
    return value || '—';
  }

  private loadLog(): void {
    this.apiService.isLoadingSubject.set(true);
    this.logEntrySubscription = this.apiService.logEntries(this.currentPage - 1, this.filters).subscribe(value => {
      this.logEntries = value;
      this.totalPages = value.page_count;
      this.totalEntryCount = value.entry_count;
      setTimeout(() => {
        this.apiService.isLoadingSubject.set(false);
      }, 250);
    });
  }

  ngOnDestroy(): void {
    this.logEntrySubscription?.unsubscribe();
    this.routerEventsSubscription?.unsubscribe();
  }
}
